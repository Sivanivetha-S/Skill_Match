package middleware

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"skillmatch/internal/handlers"
)

// RateLimiter allows at most `limit` requests per client IP in each time window.
//
// It is a simple "fixed window" counter kept in memory: cheap and easy to explain.
// Limits: it resets when the server restarts, and it sees the direct peer address
// only, so behind a reverse proxy every user would share one counter. Deployment
// (Phase 10) must handle that before enabling a proxy.
type RateLimiter struct {
	limit  int
	window time.Duration
	now    func() time.Time // replaced in tests

	mu      sync.Mutex
	clients map[string]*counter
}

type counter struct {
	count       int
	windowStart time.Time
}

// NewRateLimiter creates a limiter, for example NewRateLimiter(10, 15*time.Minute).
func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		limit:   limit,
		window:  window,
		now:     time.Now,
		clients: make(map[string]*counter),
	}
}

// allow records one request from key. It returns false, and how long to wait,
// when the client is over the limit.
func (rl *RateLimiter) allow(key string) (bool, time.Duration) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := rl.now()
	rl.pruneLocked(now)

	c, ok := rl.clients[key]
	if !ok || now.Sub(c.windowStart) >= rl.window {
		rl.clients[key] = &counter{count: 1, windowStart: now}
		return true, 0
	}
	if c.count >= rl.limit {
		return false, c.windowStart.Add(rl.window).Sub(now)
	}
	c.count++
	return true, 0
}

// pruneLocked drops finished windows so the map cannot grow without limit.
// Caller must hold rl.mu.
func (rl *RateLimiter) pruneLocked(now time.Time) {
	if len(rl.clients) < 1000 {
		return
	}
	for key, c := range rl.clients {
		if now.Sub(c.windowStart) >= rl.window {
			delete(rl.clients, key)
		}
	}
}

// Limit wraps next and answers 429 when the caller's IP is over the limit.
func (rl *RateLimiter) Limit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok, retryAfter := rl.allow(clientIP(r))
		if !ok {
			seconds := int(retryAfter.Seconds()) + 1
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			handlers.WriteError(w, http.StatusTooManyRequests, handlers.CodeRateLimited,
				"Too many attempts. Please try again later.")
			return
		}
		next.ServeHTTP(w, r)
	})
}
