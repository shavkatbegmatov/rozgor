package bot

import (
	"math"
	"sync"
	"time"
)

// Recording limits per Telegram user: a burst of entries, then a steady rate.
// A person typing in a day's receipts in one sitting stays well inside them
// (40 at once, then one every 3 seconds); a flood of messages records at most
// entryBurst + entryPerMinute·60 = 1240 rows an hour. Memory stays bounded by
// maxLimitedUsers buckets (a few hundred kilobytes at most).
const (
	entryPerMinute  = 20
	entryBurst      = 40
	maxLimitedUsers = 10000
)

// Limiter is an in-memory token bucket per Telegram user. Memory is bounded:
// at most max users are tracked; when full, idle buckets are swept (at most
// once a second) and, if still full, unknown users are refused.
type Limiter struct {
	rate  float64 // tokens per second
	burst float64
	idle  time.Duration
	max   int
	now   func() time.Time

	mu        sync.Mutex
	buckets   map[int64]*userBucket
	lastSweep time.Time
}

type userBucket struct {
	tokens float64
	last   time.Time
}

// NewLimiter allows perMinute entries per minute with the given burst for at
// most maxUsers users at a time.
func NewLimiter(perMinute, burst, maxUsers int) *Limiter {
	rate := float64(perMinute) / 60
	return &Limiter{
		rate: rate, burst: float64(burst), max: maxUsers, now: time.Now,
		idle:    time.Duration(float64(burst)/rate*float64(time.Second)) + time.Minute,
		buckets: make(map[int64]*userBucket),
	}
}

// Allow takes one token for key; a nil Limiter allows everything.
func (l *Limiter) Allow(key int64) bool {
	if l == nil {
		return true
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastSweep) >= l.idle {
		l.sweepLocked(now) // keeps idle users from accumulating
	}
	b, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) >= l.max {
			if now.Sub(l.lastSweep) >= time.Second {
				l.sweepLocked(now)
			}
			if len(l.buckets) >= l.max {
				return false
			}
		}
		b = &userBucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	} else {
		b.tokens = math.Min(l.burst, b.tokens+now.Sub(b.last).Seconds()*l.rate)
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (l *Limiter) sweepLocked(now time.Time) {
	l.lastSweep = now
	cutoff := now.Add(-l.idle)
	for k, b := range l.buckets {
		if b.last.Before(cutoff) {
			delete(l.buckets, k)
		}
	}
}

// Len reports the number of tracked users.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}
