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

// searchLimiter throttles public search queries per IP. Search is the
// most expensive public endpoint (it scans published posts), so it gets
// a simple fixed-window counter of its own.
type searchLimiter struct {
	mu      sync.Mutex
	entries map[string]*searchEntry
	limit   int
	window  time.Duration
}

type searchEntry struct {
	count int
	start time.Time
}

func newSearchLimiter(limit int, window time.Duration) *searchLimiter {
	return &searchLimiter{entries: make(map[string]*searchEntry), limit: limit, window: window}
}

// allow reports whether key may search now.
func (l *searchLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	e, ok := l.entries[key]
	if !ok || now.Sub(e.start) > l.window {
		if len(l.entries) >= 4096 {
			l.sweep(now)
		}
		l.entries[key] = &searchEntry{count: 1, start: now}
		return true
	}
	e.count++
	return e.count <= l.limit
}

// sweep drops windows that have expired. Called with mu held.
func (l *searchLimiter) sweep(now time.Time) {
	for k, e := range l.entries {
		if now.Sub(e.start) > l.window {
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
