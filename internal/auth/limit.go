package auth

import (
	"sync"
	"time"
)

// Limiter counts failures per key (an address or a username) and refuses
// attempts once a key has too many. Each failure past the free ones doubles
// the wait, up to max.
type Limiter struct {
	mu    sync.Mutex
	free  int
	base  time.Duration
	max   time.Duration
	reset time.Duration
	m     map[string]*limitEntry
	now   func() time.Time
}

type limitEntry struct {
	fails int
	until time.Time
	last  time.Time
}

// NewLimiter allows free failures, then waits base, 2×base, … up to max.
// A key with no failure for reset is forgotten.
func NewLimiter(free int, base, max, reset time.Duration) *Limiter {
	return &Limiter{free: free, base: base, max: max, reset: reset, m: map[string]*limitEntry{}, now: time.Now}
}

// Wait returns how long the key must wait before another attempt, or 0.
func (l *Limiter) Wait(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.m[key]
	if e == nil {
		return 0
	}
	now := l.now()
	if now.Sub(e.last) > l.reset {
		delete(l.m, key)
		return 0
	}
	if d := e.until.Sub(now); d > 0 {
		return d
	}
	return 0
}

// MaxKeys bounds the memory a Limiter uses. When it is full of recent keys,
// new keys must wait until old ones expire.
const MaxKeys = 50000

// Attempt starts an attempt for key. It returns how long to wait if the key
// may not try now. Otherwise the attempt is counted as a failure at once, so
// many attempts sent in parallel can't all slip through before the first
// result; call Succeed when it succeeds.
func (l *Limiter) Attempt(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	e := l.m[key]
	if e != nil && now.Sub(e.last) <= l.reset {
		if d := e.until.Sub(now); d > 0 {
			return d
		}
	}
	if e == nil && len(l.m) >= MaxKeys {
		l.sweep(now)
		if len(l.m) >= MaxKeys {
			return l.base
		}
	}
	l.fail(now, key)
	return 0
}

// Fail records a failure.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fail(l.now(), key)
}

func (l *Limiter) fail(now time.Time, key string) {
	e := l.m[key]
	if e == nil || now.Sub(e.last) > l.reset {
		e = &limitEntry{}
		l.m[key] = e
	}
	e.fails++
	e.last = now
	// After the free failures, each attempt waits base, then 2×base, …
	if over := e.fails - l.free; over >= 0 {
		d := l.base << min(over, 20)
		if d > l.max || d <= 0 {
			d = l.max
		}
		e.until = now.Add(d)
	}
}

// Succeed forgets the key's failures.
func (l *Limiter) Succeed(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.m, key)
}

func (l *Limiter) sweep(now time.Time) {
	for k, e := range l.m {
		if now.Sub(e.last) > l.reset {
			delete(l.m, k)
		}
	}
}
