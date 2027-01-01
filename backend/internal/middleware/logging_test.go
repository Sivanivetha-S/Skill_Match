package middleware

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func logOutput(t *testing.T, h http.Handler, req *http.Request) string {
	t.Helper()
	var buf bytes.Buffer
	logger := log.New(&buf, "", 0)
	Logging(logger)(h).ServeHTTP(httptest.NewRecorder(), req)
	return buf.String()
}

func TestLoggingRecordsExplicitStatus(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		w.Write([]byte("hello"))
	})
	req := httptest.NewRequest(http.MethodPost, "/brew", nil)
	req.RemoteAddr = "203.0.113.7:51234"

	line := logOutput(t, h, req)
	for _, want := range []string{"POST", "/brew", "418", "5B", "ip=203.0.113.7"} {
		if !strings.Contains(line, want) {
			t.Errorf("log line %q is missing %q", line, want)
		}
	}
}

func TestLoggingDefaultsTo200(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok")) // no WriteHeader call: Go sends 200
	})
	line := logOutput(t, h, httptest.NewRequest(http.MethodGet, "/health", nil))
	if !strings.Contains(line, " 200 ") {
		t.Errorf("log line %q should show status 200", line)
	}
}

func TestLoggingIgnoresSecondWriteHeader(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		w.WriteHeader(http.StatusInternalServerError) // Go ignores this one; so must the log
	})
	line := logOutput(t, h, httptest.NewRequest(http.MethodGet, "/x", nil))
	if !strings.Contains(line, " 201 ") {
		t.Errorf("log line %q should show the first status, 201", line)
	}
}

func TestLoggingDoesNotLogQueryString(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	line := logOutput(t, h, httptest.NewRequest(http.MethodGet, "/search?token=SECRET123", nil))
	if strings.Contains(line, "SECRET123") || strings.Contains(line, "token") {
		t.Errorf("query string leaked into log: %q", line)
	}
}

func TestLoggingIgnoresForwardedForHeader(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.RemoteAddr = "198.51.100.2:1000"
	req.Header.Set("X-Forwarded-For", "1.2.3.4")

	line := logOutput(t, h, req)
	if !strings.Contains(line, "ip=198.51.100.2") || strings.Contains(line, "1.2.3.4") {
		t.Errorf("log line %q should use the real peer address", line)
	}
}
