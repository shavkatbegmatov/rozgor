package receiptfetch

import (
	"math"
	"sync"
	"time"
)

// limiter is an in-memory token bucket per user. Memory is bounded: at most
// max users are tracked; when full, idle buckets are swept (at most once a
// second) and, if still full, unknown users are refused.
type limiter struct {
	rate  float64 // tokens per second
	burst float64
	idle  time.Duration
	max   int
	now   func() time.Time

	mu        sync.Mutex
	buckets   map[int64]*bucket
	lastSweep time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newLimiter(perMinute, burst, maxUsers int, now func() time.Time) *limiter {
	if now == nil {
		now = time.Now
	}
	rate := float64(perMinute) / 60
	return &limiter{
		rate: rate, burst: float64(burst), max: maxUsers, now: now,
		idle:    time.Duration(float64(burst)/rate*float64(time.Second)) + time.Minute,
		buckets: make(map[int64]*bucket),
	}
}

// allow takes one token for user; when none is left it says how long to wait.
func (l *limiter) allow(user int64) (bool, time.Duration) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastSweep) >= l.idle {
		l.sweepLocked(now)
	}
	b, ok := l.buckets[user]
	if !ok {
		if len(l.buckets) >= l.max {
			if now.Sub(l.lastSweep) >= time.Second {
				l.sweepLocked(now)
			}
			if len(l.buckets) >= l.max {
				return false, time.Minute
			}
		}
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[user] = b
	} else {
		b.tokens = math.Min(l.burst, b.tokens+now.Sub(b.last).Seconds()*l.rate)
		b.last = now
	}
	if b.tokens < 1 {
		return false, time.Duration((1 - b.tokens) / l.rate * float64(time.Second))
	}
	b.tokens--
	return true, 0
}

// refund gives back the token allow took for user (capped at the burst).
func (l *limiter) refund(user int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if b, ok := l.buckets[user]; ok {
		b.tokens = math.Min(l.burst, b.tokens+1)
	}
}

func (l *limiter) sweepLocked(now time.Time) {
	l.lastSweep = now
	cutoff := now.Add(-l.idle)
	for k, b := range l.buckets {
		if b.last.Before(cutoff) {
			delete(l.buckets, k)
		}
	}
}
