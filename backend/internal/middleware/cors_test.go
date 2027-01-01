package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const allowedOrigin = "http://localhost:5173"

// corsHandler wraps a simple handler and counts how often it was reached.
func corsHandler(calls *int) http.Handler {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls++
		w.WriteHeader(http.StatusOK)
	})
	return CORS([]string{allowedOrigin, " https://skillmatch.example "})(next)
}

func TestCORSNoOriginPassesThrough(t *testing.T) {
	calls := 0
	rec := httptest.NewRecorder()
	corsHandler(&calls).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))

	if calls != 1 || rec.Code != 200 {
		t.Errorf("calls=%d status=%d", calls, rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("CORS header set for a request without Origin")
	}
	if rec.Header().Get("Vary") != "Origin" {
		t.Errorf("Vary = %q, want Origin", rec.Header().Get("Vary"))
	}
}

func TestCORSAllowedOriginOnNormalRequest(t *testing.T) {
	calls := 0
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Origin", allowedOrigin)
	rec := httptest.NewRecorder()
	corsHandler(&calls).ServeHTTP(rec, req)

	if calls != 1 {
		t.Errorf("next handler calls = %d, want 1", calls)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != allowedOrigin {
		t.Errorf("Allow-Origin = %q, want %q", got, allowedOrigin)
	}
	if rec.Header().Get("Access-Control-Expose-Headers") != "Content-Disposition" {
		t.Error("Content-Disposition is not exposed")
	}
	if rec.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Error("Allow-Credentials must not be set")
	}
}

func TestCORSTrimsConfiguredOrigins(t *testing.T) {
	calls := 0
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Origin", "https://skillmatch.example")
	rec := httptest.NewRecorder()
	corsHandler(&calls).ServeHTTP(rec, req)

	if rec.Header().Get("Access-Control-Allow-Origin") != "https://skillmatch.example" {
		t.Error("origin with surrounding spaces in config was not matched")
	}
}

func TestCORSPreflightAllowed(t *testing.T) {
	calls := 0
	req := httptest.NewRequest(http.MethodOptions, "/api/v1/analyses", nil)
	req.Header.Set("Origin", allowedOrigin)
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", "authorization, content-type")
	rec := httptest.NewRecorder()
	corsHandler(&calls).ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204", rec.Code)
	}
	if calls != 0 {
		t.Error("preflight must not reach the real handler")
	}
	h := rec.Header()
	if h.Get("Access-Control-Allow-Origin") != allowedOrigin {
		t.Errorf("Allow-Origin = %q", h.Get("Access-Control-Allow-Origin"))
	}
	if !strings.Contains(h.Get("Access-Control-Allow-Methods"), "DELETE") {
		t.Errorf("Allow-Methods = %q", h.Get("Access-Control-Allow-Methods"))
	}
	for _, name := range []string{"Authorization", "Content-Type", "X-Guest-Token"} {
		if !strings.Contains(h.Get("Access-Control-Allow-Headers"), name) {
			t.Errorf("Allow-Headers %q is missing %s", h.Get("Access-Control-Allow-Headers"), name)
		}
	}
	if h.Get("Access-Control-Max-Age") == "" {
		t.Error("Max-Age not set")
	}
}

func TestCORSPreflightFromUnknownOriginIsForbidden(t *testing.T) {
	calls := 0
	req := httptest.NewRequest(http.MethodOptions, "/x", nil)
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Access-Control-Request-Method", "POST")
	rec := httptest.NewRecorder()
	corsHandler(&calls).ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden || calls != 0 {
		t.Errorf("status=%d calls=%d, want 403 and 0", rec.Code, calls)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("CORS header set for a forbidden origin")
	}
}

func TestCORSUnknownOriginGetsNoHeaders(t *testing.T) {
	calls := 0
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	corsHandler(&calls).ServeHTTP(rec, req)

	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("unknown origin received Allow-Origin")
	}
	if calls != 1 {
		t.Errorf("calls = %d; same-site requests behind a proxy must still be served", calls)
	}
}

func TestCORSPlainOptionsWithoutRequestMethodIsNotPreflight(t *testing.T) {
	calls := 0
	req := httptest.NewRequest(http.MethodOptions, "/x", nil)
	req.Header.Set("Origin", allowedOrigin)
	rec := httptest.NewRecorder()
	corsHandler(&calls).ServeHTTP(rec, req)

	if calls != 1 {
		t.Errorf("calls = %d, want 1 (plain OPTIONS goes to the handler)", calls)
	}
}

func TestCORSNeverAllowsWildcard(t *testing.T) {
	calls := 0
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Origin", "https://anything.example")
	rec := httptest.NewRecorder()
	corsHandler(&calls).ServeHTTP(rec, req)

	if rec.Header().Get("Access-Control-Allow-Origin") == "*" {
		t.Error("wildcard origin must never be returned")
	}
}
