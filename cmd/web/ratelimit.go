package main

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// loginLimiter slows down password guessing: after maxFailures wrong
// attempts inside window, an address is locked out for lockout.
type loginLimiter struct {
	mu          sync.Mutex
	entries     map[string]*limitEntry
	maxFailures int
	window      time.Duration
	lockout     time.Duration
}

type limitEntry struct {
	failures    int
	first       time.Time
	lockedUntil time.Time
}

func newLoginLimiter(maxFailures int, window, lockout time.Duration) *loginLimiter {
	return &loginLimiter{
		entries:     make(map[string]*limitEntry),
		maxFailures: maxFailures,
		window:      window,
		lockout:     lockout,
	}
}

// allow reports whether key may attempt a login now, and if not, for
// how much longer it is locked out.
func (l *loginLimiter) allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	e, ok := l.entries[key]
	if !ok {
		return true, 0
	}

	if wait := time.Until(e.lockedUntil); wait > 0 {
		return false, wait
	}

	return true, 0
}

func (l *loginLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	l.sweep(now)

	e, ok := l.entries[key]
	if !ok || now.Sub(e.first) > l.window {
		e = &limitEntry{first: now}
		l.entries[key] = e
	}

	e.failures++
	if e.failures >= l.maxFailures {
		e.lockedUntil = now.Add(l.lockout)
		e.failures = 0
		e.first = now
	}
}

func (l *loginLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// sweep drops entries that can no longer matter. Called with mu held.
func (l *loginLimiter) sweep(now time.Time) {
	if len(l.entries) < 256 {
		return
	}
	for k, e := range l.entries {
		if now.After(e.lockedUntil) && now.Sub(e.first) > l.window {
			delete(l.entries, k)
		}
	}
}

// clientIP returns the address used to key rate limits. Forwarding
// headers are only believed when TRUST_PROXY is set, because otherwise
// any visitor could forge them to dodge the limiter.
func (app *application) clientIP(r *http.Request) string {
	if app.trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}

	return host
}
