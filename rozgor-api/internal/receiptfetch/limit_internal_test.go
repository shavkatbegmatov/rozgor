package receiptfetch

// tokensOf is user's current balance (a user never seen has a full bucket).
func (l *limiter) tokensOf(user int64) float64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if b, ok := l.buckets[user]; ok {
		return b.tokens
	}
	return l.burst
}
