package middleware

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"skillmatch/internal/auth"
)

const testSecret = "middleware-test-secret-at-least-32-chars"

func newManager(t *testing.T) *auth.TokenManager {
	t.Helper()
	m, err := auth.NewTokenManager(testSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// whoami replies with the identity the middleware put in the request context.
var whoami = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	switch {
	case id.IsUser():
		fmt.Fprintf(w, "user=%d", id.UserID)
	case id.IsGuest():
		fmt.Fprintf(w, "guest=%s", id.GuestTokenHash)
	default:
		fmt.Fprint(w, "anonymous")
	}
})

func call(mw func(http.Handler) http.Handler, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	mw(whoami).ServeHTTP(rec, req)
	return rec
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) (code, message string) {
	t.Helper()
	var body struct {
		Error struct{ Code, Message string }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("not JSON: %q", rec.Body.String())
	}
	return body.Error.Code, body.Error.Message
}

func TestRequireUser(t *testing.T) {
	m := newManager(t)
	mw := RequireUser(m)
	good, _ := m.Issue(7)
	expired, _ := m.WithClock(func() time.Time { return time.Now().Add(-48 * time.Hour) }).Issue(7)
	otherSecret, _ := auth.NewTokenManager("a-completely-different-secret-32-chars!", time.Hour)
	forged, _ := otherSecret.Issue(7)

	tests := []struct {
		name       string
		headers    map[string]string
		wantStatus int
		wantBody   string // prefix of body on success, or text in the error message
	}{
		{"valid token", map[string]string{"Authorization": "Bearer " + good}, 200, "user=7"},
		{"scheme is case-insensitive", map[string]string{"Authorization": "bearer " + good}, 200, "user=7"},
		{"no header", nil, 401, "required"},
		{"wrong scheme", map[string]string{"Authorization": "Basic " + good}, 401, "Bearer"},
		{"token only, no scheme", map[string]string{"Authorization": good}, 401, "Bearer"},
		{"empty token", map[string]string{"Authorization": "Bearer "}, 401, "Bearer"},
		{"garbage token", map[string]string{"Authorization": "Bearer abc.def.ghi"}, 401, "Invalid"},
		{"expired token", map[string]string{"Authorization": "Bearer " + expired}, 401, "expired"},
		{"token signed with another secret", map[string]string{"Authorization": "Bearer " + forged}, 401, "Invalid"},
		{"guest token is not enough", map[string]string{GuestTokenHeader: strings.Repeat("A", 43)}, 401, "required"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := call(mw, tc.headers)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantStatus == 200 {
				if rec.Body.String() != tc.wantBody {
					t.Errorf("body = %q, want %q", rec.Body.String(), tc.wantBody)
				}
				return
			}
			code, msg := errorCode(t, rec)
			if code != "UNAUTHORIZED" || !strings.Contains(msg, tc.wantBody) {
				t.Errorf("code=%q message=%q, want UNAUTHORIZED containing %q", code, msg, tc.wantBody)
			}
			if rec.Header().Get("WWW-Authenticate") == "" {
				t.Error("401 without WWW-Authenticate header")
			}
		})
	}
}

func TestOptionalUser(t *testing.T) {
	m := newManager(t)
	mw := OptionalUser(m)
	good, _ := m.Issue(3)

	if rec := call(mw, nil); rec.Code != 200 || rec.Body.String() != "anonymous" {
		t.Errorf("anonymous: %d %q", rec.Code, rec.Body.String())
	}
	if rec := call(mw, map[string]string{"Authorization": "Bearer " + good}); rec.Body.String() != "user=3" {
		t.Errorf("valid token: %q", rec.Body.String())
	}
	// A broken token must not silently downgrade to anonymous.
	if rec := call(mw, map[string]string{"Authorization": "Bearer nonsense"}); rec.Code != 401 {
		t.Errorf("bad token: status %d, want 401", rec.Code)
	}
	// Guest headers are ignored in this mode.
	if rec := call(mw, map[string]string{GuestTokenHeader: strings.Repeat("A", 43)}); rec.Body.String() != "anonymous" {
		t.Errorf("guest header in optional mode: %q", rec.Body.String())
	}
}

func TestUserOrGuest(t *testing.T) {
	m := newManager(t)
	mw := UserOrGuest(m)
	good, _ := m.Issue(5)
	guest, _ := auth.NewGuestToken(time.Now())

	rec := call(mw, map[string]string{GuestTokenHeader: guest.Value})
	if rec.Code != 200 || rec.Body.String() != "guest="+guest.Hash {
		t.Errorf("guest: %d %q", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), guest.Value) {
		t.Error("the raw guest token reached the handler; only the hash should")
	}

	if rec := call(mw, map[string]string{"Authorization": "Bearer " + good}); rec.Body.String() != "user=5" {
		t.Errorf("user: %q", rec.Body.String())
	}

	// A valid JWT wins over a guest header.
	both := map[string]string{"Authorization": "Bearer " + good, GuestTokenHeader: guest.Value}
	if rec := call(mw, both); rec.Body.String() != "user=5" {
		t.Errorf("both headers: %q, want user=5", rec.Body.String())
	}

	// A bad JWT is rejected even when a valid guest token is also sent.
	badJWT := map[string]string{"Authorization": "Bearer nonsense", GuestTokenHeader: guest.Value}
	if rec := call(mw, badJWT); rec.Code != 401 {
		t.Errorf("bad JWT + guest token: status %d, want 401", rec.Code)
	}

	for name, h := range map[string]map[string]string{
		"malformed guest token": {GuestTokenHeader: "not-a-real-token"},
		"sql in guest token":    {GuestTokenHeader: "' OR 1=1 --"},
		"no credentials":        nil,
	} {
		if rec := call(mw, h); rec.Code != 401 {
			t.Errorf("%s: status %d, want 401", name, rec.Code)
		}
	}
}
