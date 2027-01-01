package main

import (
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"skillmatch/internal/auth"
	"skillmatch/internal/config"
	"skillmatch/internal/database"
	"skillmatch/internal/middleware"
)

const testSecret = "integration-test-secret-at-least-32-chars"

// testServer is the real router on top of a temporary SQLite database.
type testServer struct {
	h      http.Handler
	db     *sql.DB
	tokens *auth.TokenManager
}

func newTestServer(t *testing.T, authLimit int) *testServer {
	t.Helper()
	db, err := database.Connect(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}

	tokens, err := auth.NewTokenManager(testSecret, auth.TokenTTL)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := auth.NewService(auth.NewStore(db), tokens, bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	h := newRouter(routerDeps{
		DB:          db,
		Config:      config.Config{AllowedOrigins: []string{"http://localhost:5173"}},
		Auth:        svc,
		Tokens:      tokens,
		AuthLimiter: middleware.NewRateLimiter(authLimit, 15*time.Minute),
		Logger:      log.New(io.Discard, "", 0),
	})
	return &testServer{h: h, db: db, tokens: tokens}
}

func (s *testServer) do(method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("response is not JSON: %q", rec.Body.String())
	}
	return m
}

func errInfo(t *testing.T, rec *httptest.ResponseRecorder) (code, message string, details map[string]any) {
	t.Helper()
	e, _ := decode(t, rec)["error"].(map[string]any)
	if e == nil {
		t.Fatalf("no error object in %q", rec.Body.String())
	}
	code, _ = e["code"].(string)
	message, _ = e["message"].(string)
	details, _ = e["details"].(map[string]any)
	return
}

func bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

const validRegistration = `{"full_name":"Asha K","email":"Asha@Example.com","password":"correct-horse"}`

func register(t *testing.T, s *testServer) (token string, userID float64) {
	t.Helper()
	rec := s.do("POST", "/api/v1/auth/register", validRegistration, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", rec.Code, rec.Body.String())
	}
	body := decode(t, rec)
	user := body["user"].(map[string]any)
	return body["token"].(string), user["id"].(float64)
}

func TestRegisterLoginMeFlow(t *testing.T) {
	s := newTestServer(t, 1000)

	// Register
	rec := s.do("POST", "/api/v1/auth/register", validRegistration, nil)
	if rec.Code != 201 {
		t.Fatalf("register status %d: %s", rec.Code, rec.Body.String())
	}
	reg := decode(t, rec)
	user := reg["user"].(map[string]any)
	if user["email"] != "asha@example.com" || user["full_name"] != "Asha K" || user["id"].(float64) < 1 {
		t.Errorf("user = %v", user)
	}
	if reg["token"].(string) == "" {
		t.Error("no token in register response")
	}

	// Login (email in a different case)
	rec = s.do("POST", "/api/v1/auth/login", `{"email":"ASHA@example.com","password":"correct-horse"}`, nil)
	if rec.Code != 200 {
		t.Fatalf("login status %d: %s", rec.Code, rec.Body.String())
	}
	token := decode(t, rec)["token"].(string)

	// Me
	rec = s.do("GET", "/api/v1/auth/me", "", bearer(token))
	if rec.Code != 200 {
		t.Fatalf("me status %d: %s", rec.Code, rec.Body.String())
	}
	me := decode(t, rec)["user"].(map[string]any)
	if me["email"] != "asha@example.com" {
		t.Errorf("me = %v", me)
	}
}

func TestResponsesNeverContainPasswordData(t *testing.T) {
	s := newTestServer(t, 1000)
	var bodies []string
	bodies = append(bodies, s.do("POST", "/api/v1/auth/register", validRegistration, nil).Body.String())
	login := s.do("POST", "/api/v1/auth/login", `{"email":"asha@example.com","password":"correct-horse"}`, nil)
	bodies = append(bodies, login.Body.String())
	token := decode(t, login)["token"].(string)
	bodies = append(bodies, s.do("GET", "/api/v1/auth/me", "", bearer(token)).Body.String())
	bodies = append(bodies, s.do("POST", "/api/v1/auth/login", `{"email":"asha@example.com","password":"wrong"}`, nil).Body.String())

	// Look for a password field, a hash, or the plain password. The word "password"
	// inside a normal message such as "Invalid email or password." is fine.
	for i, b := range bodies {
		lower := strings.ToLower(b)
		if strings.Contains(lower, `"password`) || strings.Contains(lower, "password_hash") ||
			strings.Contains(b, "$2a$") || strings.Contains(b, "$2b$") || strings.Contains(b, "correct-horse") {
			t.Errorf("response %d exposes password data: %s", i, b)
		}
	}
}

func TestRegisterValidation(t *testing.T) {
	s := newTestServer(t, 1000)

	t.Run("all fields missing", func(t *testing.T) {
		rec := s.do("POST", "/api/v1/auth/register", `{}`, nil)
		code, _, details := errInfo(t, rec)
		if rec.Code != 400 || code != "VALIDATION_ERROR" {
			t.Fatalf("status %d code %s", rec.Code, code)
		}
		for _, f := range []string{"full_name", "email", "password"} {
			if _, ok := details[f]; !ok {
				t.Errorf("no error reported for %q: %v", f, details)
			}
		}
	})

	cases := []struct{ name, body, field string }{
		{"bad email", `{"full_name":"A","email":"not-an-email","password":"correct-horse"}`, "email"},
		{"short password", `{"full_name":"A","email":"a@b.com","password":"short"}`, "password"},
		{"password over 72 bytes", `{"full_name":"A","email":"a@b.com","password":"` + strings.Repeat("x", 73) + `"}`, "password"},
		{"blank name", `{"full_name":"   ","email":"a@b.com","password":"correct-horse"}`, "full_name"},
		{"name too long", `{"full_name":"` + strings.Repeat("n", 101) + `","email":"a@b.com","password":"correct-horse"}`, "full_name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := s.do("POST", "/api/v1/auth/register", tc.body, nil)
			code, _, details := errInfo(t, rec)
			if rec.Code != 400 || code != "VALIDATION_ERROR" {
				t.Fatalf("status %d code %s", rec.Code, code)
			}
			if _, ok := details[tc.field]; !ok {
				t.Errorf("no error for %q: %v", tc.field, details)
			}
		})
	}

	t.Run("nothing was stored after failures", func(t *testing.T) {
		var n int
		s.db.QueryRow(`SELECT COUNT(1) FROM users`).Scan(&n)
		if n != 0 {
			t.Errorf("users = %d, want 0", n)
		}
	})

	t.Run("unknown field rejected (mass assignment)", func(t *testing.T) {
		rec := s.do("POST", "/api/v1/auth/register",
			`{"full_name":"A","email":"a@b.com","password":"correct-horse","id":1,"is_admin":true}`, nil)
		if code, _, _ := errInfo(t, rec); rec.Code != 400 || code != "BAD_REQUEST" {
			t.Errorf("status %d code %s", rec.Code, code)
		}
	})

	t.Run("not JSON", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/v1/auth/register", strings.NewReader("email=a"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		s.h.ServeHTTP(rec, req)
		if rec.Code != 415 {
			t.Errorf("status %d, want 415", rec.Code)
		}
	})
}

func TestRegisterDuplicateEmail(t *testing.T) {
	s := newTestServer(t, 1000)
	register(t, s)

	for _, email := range []string{"asha@example.com", "ASHA@EXAMPLE.COM"} {
		body := `{"full_name":"Other","email":"` + email + `","password":"another-pass"}`
		rec := s.do("POST", "/api/v1/auth/register", body, nil)
		if code, _, _ := errInfo(t, rec); rec.Code != 409 || code != "EMAIL_TAKEN" {
			t.Errorf("%s: status %d code %s, want 409 EMAIL_TAKEN", email, rec.Code, code)
		}
	}
}

func TestLoginFailures(t *testing.T) {
	s := newTestServer(t, 1000)
	register(t, s)

	wrongPassword := s.do("POST", "/api/v1/auth/login", `{"email":"asha@example.com","password":"wrong-password"}`, nil)
	unknownEmail := s.do("POST", "/api/v1/auth/login", `{"email":"nobody@example.com","password":"correct-horse"}`, nil)

	for name, rec := range map[string]*httptest.ResponseRecorder{"wrong password": wrongPassword, "unknown email": unknownEmail} {
		if code, _, _ := errInfo(t, rec); rec.Code != 401 || code != "INVALID_CREDENTIALS" {
			t.Errorf("%s: status %d code %s", name, rec.Code, code)
		}
	}
	// The two failures must be indistinguishable to the client.
	if wrongPassword.Body.String() != unknownEmail.Body.String() {
		t.Errorf("responses differ:\n%s\n%s", wrongPassword.Body.String(), unknownEmail.Body.String())
	}

	rec := s.do("POST", "/api/v1/auth/login", `{"email":"","password":""}`, nil)
	if code, _, _ := errInfo(t, rec); rec.Code != 400 || code != "VALIDATION_ERROR" {
		t.Errorf("empty login: status %d code %s", rec.Code, code)
	}
}

func TestMeRequiresValidToken(t *testing.T) {
	s := newTestServer(t, 1000)
	goodToken, userID := register(t, s)

	expired, _ := s.tokens.WithClock(func() time.Time { return time.Now().Add(-48 * time.Hour) }).Issue(int64(userID))
	otherTokens, _ := auth.NewTokenManager("some-other-secret-that-is-32-chars-long", time.Hour)
	forged, _ := otherTokens.Issue(int64(userID))

	tests := []struct {
		name    string
		headers map[string]string
		want    int
		inMsg   string
	}{
		{"valid", bearer(goodToken), 200, ""},
		{"no header", nil, 401, "required"},
		{"garbage", bearer("abc.def.ghi"), 401, "Invalid"},
		{"expired", bearer(expired), 401, "expired"},
		{"signed with another secret", bearer(forged), 401, "Invalid"},
		{"guest token header only", map[string]string{"X-Guest-Token": strings.Repeat("A", 43)}, 401, "required"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := s.do("GET", "/api/v1/auth/me", "", tc.headers)
			if rec.Code != tc.want {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
			if tc.want == 401 {
				if code, msg, _ := errInfo(t, rec); code != "UNAUTHORIZED" || !strings.Contains(msg, tc.inMsg) {
					t.Errorf("code %q message %q", code, msg)
				}
			}
		})
	}
}

func TestTokenOfDeletedAccountStopsWorking(t *testing.T) {
	s := newTestServer(t, 1000)
	token, userID := register(t, s)

	if _, err := s.db.Exec(`DELETE FROM users WHERE id = ?`, int64(userID)); err != nil {
		t.Fatal(err)
	}
	rec := s.do("GET", "/api/v1/auth/me", "", bearer(token))
	if rec.Code != 401 {
		t.Errorf("status %d, want 401 for a deleted account", rec.Code)
	}
}

func TestAuthRateLimit(t *testing.T) {
	s := newTestServer(t, 3)
	bad := `{"email":"a@b.com","password":"wrong-password"}`

	for i := 1; i <= 3; i++ {
		if rec := s.do("POST", "/api/v1/auth/login", bad, nil); rec.Code != 401 {
			t.Fatalf("attempt %d: status %d, want 401", i, rec.Code)
		}
	}
	rec := s.do("POST", "/api/v1/auth/login", bad, nil)
	if code, _, _ := errInfo(t, rec); rec.Code != 429 || code != "RATE_LIMITED" {
		t.Fatalf("4th attempt: status %d code %s, want 429 RATE_LIMITED", rec.Code, code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Error("no Retry-After header")
	}
	// Register shares the same limit, so an attacker cannot switch endpoints.
	if rec := s.do("POST", "/api/v1/auth/register", validRegistration, nil); rec.Code != 429 {
		t.Errorf("register after login attempts: status %d, want 429", rec.Code)
	}
	// /me is not rate limited.
	if rec := s.do("GET", "/api/v1/auth/me", "", nil); rec.Code != 401 {
		t.Errorf("/me status %d, want 401 (not 429)", rec.Code)
	}
}

func TestCORSAppliesToAuthRoutes(t *testing.T) {
	s := newTestServer(t, 1000)
	rec := s.do("OPTIONS", "/api/v1/auth/login", "", map[string]string{
		"Origin":                         "http://localhost:5173",
		"Access-Control-Request-Method":  "POST",
		"Access-Control-Request-Headers": "content-type",
	})
	if rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
		t.Errorf("preflight: status %d, ACAO %q", rec.Code, rec.Header().Get("Access-Control-Allow-Origin"))
	}
	// A preflight must not count against the login rate limit.
	s2 := newTestServer(t, 1)
	for i := 0; i < 3; i++ {
		s2.do("OPTIONS", "/api/v1/auth/login", "", map[string]string{
			"Origin": "http://localhost:5173", "Access-Control-Request-Method": "POST"})
	}
	if rec := s2.do("POST", "/api/v1/auth/login", `{"email":"a@b.com","password":"x"}`, nil); rec.Code != 401 {
		t.Errorf("first real login after preflights: status %d, want 401", rec.Code)
	}
}

func TestHealthStillWorks(t *testing.T) {
	s := newTestServer(t, 1000)
	rec := s.do("GET", "/health", "", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Errorf("health: %d %s", rec.Code, rec.Body.String())
	}
}
