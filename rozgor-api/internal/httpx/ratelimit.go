package httpx

import (
	"context"
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

// DefaultMaxBuckets caps the clients one limiter tracks (~100 B each).
const DefaultMaxBuckets = 20000

// RateLimiter is an in-memory token bucket per client. IPv4 clients are keyed
// by address, IPv6 clients by their /64 (one subscriber usually owns a whole
// /64, so per-address buckets would be trivial to evade). The number of
// buckets is capped: when full, idle buckets are swept once and, if still
// full, requests from new clients are refused instead of growing the map.
type RateLimiter struct {
	rate       float64 // tokens per second
	burst      float64
	idle       time.Duration
	maxBuckets int
	now        func() time.Time

	mu        sync.Mutex
	buckets   map[netip.Prefix]*bucket
	lastSweep time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

// NewRateLimiter allows perMinute requests per minute with the given burst.
// Buckets idle for longer than a full refill are dropped by Cleanup.
func NewRateLimiter(perMinute, burst int) *RateLimiter {
	rate := float64(perMinute) / 60
	idle := time.Duration(float64(burst)/rate*float64(time.Second)) + time.Minute
	return &RateLimiter{
		rate:       rate,
		burst:      float64(burst),
		idle:       idle,
		maxBuckets: DefaultMaxBuckets,
		now:        time.Now,
		buckets:    make(map[netip.Prefix]*bucket),
	}
}

// WithMaxBuckets sets the bucket cap (for tests and tuning).
func (l *RateLimiter) WithMaxBuckets(n int) *RateLimiter {
	l.maxBuckets = n
	return l
}

// ClientKey maps an address to its rate-limit key: the IPv4 address, or the
// IPv6 /64. The zero Addr maps to the zero Prefix (one shared bucket).
func ClientKey(ip netip.Addr) netip.Prefix {
	ip = ip.Unmap()
	switch {
	case ip.Is4():
		return netip.PrefixFrom(ip, 32)
	case ip.Is6():
		p, _ := ip.WithZone("").Prefix(64)
		return p
	}
	return netip.Prefix{}
}

// Allow takes one token for ip. When none is left (or the limiter is full)
// it returns false and how long to wait.
func (l *RateLimiter) Allow(ip netip.Addr) (bool, time.Duration) {
	key := ClientKey(ip)
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) >= l.maxBuckets {
			// Sweep at most once a second so a flood of new keys cannot make
			// every request O(n).
			if now.Sub(l.lastSweep) >= time.Second {
				l.sweepLocked(now)
			}
			if len(l.buckets) >= l.maxBuckets {
				return false, time.Minute
			}
		}
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	} else {
		b.tokens = math.Min(l.burst, b.tokens+now.Sub(b.last).Seconds()*l.rate)
		b.last = now
	}
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	return false, time.Duration((1 - b.tokens) / l.rate * float64(time.Second))
}

// Cleanup drops buckets that have been idle long enough to be full again.
func (l *RateLimiter) Cleanup() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweepLocked(l.now())
}

func (l *RateLimiter) sweepLocked(now time.Time) {
	l.lastSweep = now
	cutoff := now.Add(-l.idle)
	for k, b := range l.buckets {
		if b.last.Before(cutoff) {
			delete(l.buckets, k)
		}
	}
}

// Len reports the number of tracked clients.
func (l *RateLimiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}

// RunCleanup calls Cleanup every interval until ctx is done.
func (l *RateLimiter) RunCleanup(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			l.Cleanup()
		}
	}
}

// Middleware rejects requests over the limit with 429 rate_limited.
func (l *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ok, wait := l.Allow(ClientIP(r)); !ok {
			secs := int(math.Ceil(wait.Seconds()))
			if secs < 1 {
				secs = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			WriteError(w, r, TooManyRequests())
			return
		}
		next.ServeHTTP(w, r)
	})
}
