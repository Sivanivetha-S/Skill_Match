// Package middleware holds functions that wrap every HTTP request.
package middleware

import (
	"log"
	"net"
	"net/http"
	"time"
)

// Logging writes one line per request: method, path, status, bytes, duration, client IP.
//
// Only the path is logged, never the query string or headers, because those
// can hold tokens or personal data. Request bodies are never logged.
func Logging(logger *log.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

			next.ServeHTTP(rec, r)

			logger.Printf("%s %s %d %dB %s ip=%s",
				r.Method, r.URL.Path, rec.status, rec.bytes,
				time.Since(start).Round(time.Microsecond), clientIP(r))
		})
	}
}

// statusRecorder remembers the status code and size written by the handler.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	bytes       int
	wroteHeader bool
}

func (s *statusRecorder) WriteHeader(code int) {
	if !s.wroteHeader {
		s.status = code
		s.wroteHeader = true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	s.wroteHeader = true // an implicit 200 was sent
	n, err := s.ResponseWriter.Write(b)
	s.bytes += n
	return n, err
}

// Unwrap lets http.ResponseController reach the real writer (flushing, deadlines).
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// clientIP returns the direct peer address. X-Forwarded-For is deliberately
// ignored for now because clients can fake it; revisit when deploying behind a proxy.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
