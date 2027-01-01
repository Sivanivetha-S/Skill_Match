package middleware

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func limited(rl *RateLimiter, ip string) *httptest.ResponseRecorder {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	req.RemoteAddr = ip + ":4000"
	rec := httptest.NewRecorder()
	rl.Limit(ok).ServeHTTP(rec, req)
	return rec
}

func TestRateLimiterBlocksAfterLimit(t *testing.T) {
	rl := NewRateLimiter(3, 15*time.Minute)

	for i := 1; i <= 3; i++ {
		if rec := limited(rl, "203.0.113.1"); rec.Code != 200 {
			t.Fatalf("request %d: status %d, want 200", i, rec.Code)
		}
	}
	rec := limited(rl, "203.0.113.1")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("4th request: status %d, want 429", rec.Code)
	}
	if secs, err := strconv.Atoi(rec.Header().Get("Retry-After")); err != nil || secs <= 0 || secs > 15*60+1 {
		t.Errorf("Retry-After = %q", rec.Header().Get("Retry-After"))
	}
	code, _ := errorCode(t, rec)
	if code != "RATE_LIMITED" {
		t.Errorf("code = %q, want RATE_LIMITED", code)
	}
}

func TestRateLimiterIsPerIP(t *testing.T) {
	rl := NewRateLimiter(1, time.Minute)
	if limited(rl, "203.0.113.1").Code != 200 {
		t.Fatal("first IP blocked")
	}
	if limited(rl, "203.0.113.1").Code != 429 {
		t.Fatal("first IP not blocked on 2nd request")
	}
	if limited(rl, "203.0.113.2").Code != 200 {
		t.Error("a different IP was blocked")
	}
}

func TestRateLimiterWindowResets(t *testing.T) {
	now := time.Now()
	rl := NewRateLimiter(2, 15*time.Minute)
	rl.now = func() time.Time { return now }

	limited(rl, "203.0.113.1")
	limited(rl, "203.0.113.1")
	if limited(rl, "203.0.113.1").Code != 429 {
		t.Fatal("not blocked at limit")
	}

	now = now.Add(14 * time.Minute)
	if limited(rl, "203.0.113.1").Code != 429 {
		t.Error("unblocked before the window ended")
	}
	now = now.Add(2 * time.Minute) // 16 minutes after the first request
	if limited(rl, "203.0.113.1").Code != 200 {
		t.Error("still blocked after the window ended")
	}
}

func TestRateLimiterPrunesOldClients(t *testing.T) {
	now := time.Now()
	rl := NewRateLimiter(5, time.Minute)
	rl.now = func() time.Time { return now }

	for i := 0; i < 1000; i++ {
		rl.allow("ip-" + strconv.Itoa(i))
	}
	now = now.Add(2 * time.Minute)
	rl.allow("fresh")

	rl.mu.Lock()
	defer rl.mu.Unlock()
	if len(rl.clients) != 1 {
		t.Errorf("clients map has %d entries after pruning, want 1", len(rl.clients))
	}
}
