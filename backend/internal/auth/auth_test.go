package auth

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"skillmatch/internal/database"
)

const testSecret = "unit-test-secret-that-is-at-least-32-chars"

func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := database.Connect(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return db
}

func newTestService(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	db := newTestDB(t)
	tokens, err := NewTokenManager(testSecret, TokenTTL)
	if err != nil {
		t.Fatalf("NewTokenManager: %v", err)
	}
	svc, err := NewService(NewStore(db), tokens, bcrypt.MinCost) // MinCost keeps tests fast
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc, db
}

// ---------- JWT tokens ----------

func TestTokenRoundTrip(t *testing.T) {
	m, _ := NewTokenManager(testSecret, time.Hour)
	token, err := m.Issue(42)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	id, err := m.Verify(token)
	if err != nil || id != 42 {
		t.Errorf("Verify = %d, %v; want 42, nil", id, err)
	}
}

func TestNewTokenManagerRejectsWeakSecret(t *testing.T) {
	for _, secret := range []string{"", "short", strings.Repeat("a", MinSecretLength-1)} {
		if _, err := NewTokenManager(secret, time.Hour); err == nil {
			t.Errorf("secret of %d chars was accepted", len(secret))
		}
	}
	if _, err := NewTokenManager(strings.Repeat("a", MinSecretLength), time.Hour); err != nil {
		t.Errorf("secret of minimum length rejected: %v", err)
	}
	if _, err := NewTokenManager(testSecret, 0); err == nil {
		t.Error("zero lifetime accepted")
	}
}

func TestTokenExpires(t *testing.T) {
	base := time.Now()
	issuer, _ := NewTokenManager(testSecret, time.Hour)
	issuer = issuer.WithClock(func() time.Time { return base })
	token, _ := issuer.Issue(7)

	at := func(d time.Duration) *TokenManager {
		m, _ := NewTokenManager(testSecret, time.Hour)
		return m.WithClock(func() time.Time { return base.Add(d) })
	}

	if _, err := at(30 * time.Minute).Verify(token); err != nil {
		t.Errorf("token rejected before expiry: %v", err)
	}
	if _, err := at(2 * time.Hour).Verify(token); !errors.Is(err, ErrExpiredToken) {
		t.Errorf("after expiry: err = %v, want ErrExpiredToken", err)
	}
}

func TestDefaultTokenLifetimeIs24Hours(t *testing.T) {
	base := time.Now()
	m, _ := NewTokenManager(testSecret, TokenTTL)
	token, _ := m.WithClock(func() time.Time { return base }).Issue(1)

	check := func(d time.Duration) error {
		_, err := m.WithClock(func() time.Time { return base.Add(d) }).Verify(token)
		return err
	}
	if err := check(23 * time.Hour); err != nil {
		t.Errorf("valid at 23h: %v", err)
	}
	if err := check(25 * time.Hour); !errors.Is(err, ErrExpiredToken) {
		t.Errorf("at 25h: %v, want expired", err)
	}
}

func TestVerifyRejectsBadTokens(t *testing.T) {
	m, _ := NewTokenManager(testSecret, time.Hour)
	good, _ := m.Issue(1)
	now := time.Now()
	claims := func(mod func(*jwt.RegisteredClaims)) jwt.RegisteredClaims {
		c := jwt.RegisteredClaims{
			Issuer: "skillmatch", Subject: "1",
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		}
		mod(&c)
		return c
	}
	sign := func(method jwt.SigningMethod, key any, c jwt.RegisteredClaims) string {
		s, err := jwt.NewWithClaims(method, c).SignedString(key)
		if err != nil {
			t.Fatalf("sign: %v", err)
		}
		return s
	}

	// Replace the payload of a valid token with one for user 2, keeping the old signature.
	parts := strings.Split(good, ".")
	forgedPayload := base64.RawURLEncoding.EncodeToString(
		[]byte(`{"iss":"skillmatch","sub":"2","exp":` + "99999999999" + `}`))
	tampered := parts[0] + "." + forgedPayload + "." + parts[2]

	otherSecret := []byte("another-secret-that-is-also-32-chars-long")

	tests := []struct {
		name  string
		token string
	}{
		{"empty", ""},
		{"garbage", "not-a-token"},
		{"two parts only", "abc.def"},
		{"tampered payload", tampered},
		{"signed with other secret", sign(jwt.SigningMethodHS256, otherSecret, claims(func(*jwt.RegisteredClaims) {}))},
		{"alg none", sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, claims(func(*jwt.RegisteredClaims) {}))},
		{"wrong algorithm HS512", sign(jwt.SigningMethodHS512, []byte(testSecret), claims(func(*jwt.RegisteredClaims) {}))},
		{"no expiry", sign(jwt.SigningMethodHS256, []byte(testSecret), claims(func(c *jwt.RegisteredClaims) { c.ExpiresAt = nil }))},
		{"wrong issuer", sign(jwt.SigningMethodHS256, []byte(testSecret), claims(func(c *jwt.RegisteredClaims) { c.Issuer = "someone-else" }))},
		{"non-numeric subject", sign(jwt.SigningMethodHS256, []byte(testSecret), claims(func(c *jwt.RegisteredClaims) { c.Subject = "abc" }))},
		{"zero subject", sign(jwt.SigningMethodHS256, []byte(testSecret), claims(func(c *jwt.RegisteredClaims) { c.Subject = "0" }))},
		{"issued in the future", sign(jwt.SigningMethodHS256, []byte(testSecret), claims(func(c *jwt.RegisteredClaims) { c.IssuedAt = jwt.NewNumericDate(now.Add(time.Hour)) }))},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if id, err := m.Verify(tc.token); !errors.Is(err, ErrInvalidToken) {
				t.Errorf("Verify = %d, %v; want ErrInvalidToken", id, err)
			}
		})
	}
}

func TestTokenContainsNoPersonalData(t *testing.T) {
	m, _ := NewTokenManager(testSecret, time.Hour)
	token, _ := m.Issue(5)
	payload, err := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[1])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), "@") || strings.Contains(string(payload), "email") {
		t.Errorf("token payload has personal data: %s", payload)
	}
}

// ---------- Guest tokens ----------

func TestNewGuestToken(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	g, err := NewGuestToken(now)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Value) != 43 { // 32 random bytes in base64url without padding
		t.Errorf("token length = %d, want 43", len(g.Value))
	}
	if !ValidGuestTokenFormat(g.Value) {
		t.Error("generated token fails its own format check")
	}
	if g.Hash != HashGuestToken(g.Value) || g.Hash == g.Value || len(g.Hash) != 64 {
		t.Errorf("bad hash %q", g.Hash)
	}
	if want := now.Add(24 * time.Hour); !g.ExpiresAt.Equal(want) {
		t.Errorf("ExpiresAt = %v, want %v (24-hour retention)", g.ExpiresAt, want)
	}
}

func TestGuestTokensAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		g, _ := NewGuestToken(time.Now())
		if seen[g.Value] {
			t.Fatal("duplicate guest token generated")
		}
		seen[g.Value] = true
	}
}

func TestValidGuestTokenFormat(t *testing.T) {
	good, _ := NewGuestToken(time.Now())
	tests := map[string]bool{
		good.Value:              true,
		"":                      false,
		"short":                 false,
		strings.Repeat("a", 44): false, // wrong length
		strings.Repeat("!", 43): false, // not base64url
		good.Value + "A":        false,
		"' OR 1=1 --":           false,
	}
	for in, want := range tests {
		if got := ValidGuestTokenFormat(in); got != want {
			t.Errorf("ValidGuestTokenFormat(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestIdentity(t *testing.T) {
	if !(Identity{}).IsAnonymous() {
		t.Error("zero Identity should be anonymous")
	}
	if u := (Identity{UserID: 3}); !u.IsUser() || u.IsGuest() || u.IsAnonymous() {
		t.Error("user identity flags wrong")
	}
	if g := (Identity{GuestTokenHash: "h"}); !g.IsGuest() || g.IsUser() || g.IsAnonymous() {
		t.Error("guest identity flags wrong")
	}
	ctx := WithIdentity(context.Background(), Identity{UserID: 9})
	if FromContext(ctx).UserID != 9 {
		t.Error("identity not found in context")
	}
	if !FromContext(context.Background()).IsAnonymous() {
		t.Error("empty context should give anonymous identity")
	}
}

// ---------- Register and login ----------

func TestRegister(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()

	user, token, err := svc.Register(ctx, "  Asha K  ", "  Asha@Example.COM ", "correct-horse")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if user.ID == 0 || user.Email != "asha@example.com" || user.FullName != "Asha K" {
		t.Errorf("user = %+v", user)
	}
	if user.CreatedAt.IsZero() {
		t.Error("CreatedAt was not loaded")
	}
	if id, err := svc.tokens.Verify(token); err != nil || id != user.ID {
		t.Errorf("returned token verifies to %d, %v; want %d", id, err, user.ID)
	}

	// The password must be stored only as a bcrypt hash.
	var stored string
	db.QueryRow(`SELECT password_hash FROM users WHERE id = ?`, user.ID).Scan(&stored)
	if stored == "correct-horse" || !strings.HasPrefix(stored, "$2") {
		t.Errorf("stored value %q is not a bcrypt hash", stored)
	}
	if bcrypt.CompareHashAndPassword([]byte(stored), []byte("correct-horse")) != nil {
		t.Error("stored hash does not match the password")
	}
}

func TestRegisterDuplicateEmail(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	if _, _, err := svc.Register(ctx, "Asha", "asha@example.com", "correct-horse"); err != nil {
		t.Fatal(err)
	}
	for _, email := range []string{"asha@example.com", "ASHA@example.com", " Asha@Example.com "} {
		if _, _, err := svc.Register(ctx, "Other", email, "another-pass"); !errors.Is(err, ErrEmailTaken) {
			t.Errorf("Register(%q) err = %v, want ErrEmailTaken", email, err)
		}
	}
	var n int
	db.QueryRow(`SELECT COUNT(1) FROM users`).Scan(&n)
	if n != 1 {
		t.Errorf("users = %d, want 1", n)
	}
}

func TestLogin(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	registered, _, _ := svc.Register(ctx, "Asha", "asha@example.com", "correct-horse")

	user, token, err := svc.Login(ctx, " ASHA@example.com ", "correct-horse")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if user.ID != registered.ID {
		t.Errorf("logged in as %d, want %d", user.ID, registered.ID)
	}
	if id, err := svc.tokens.Verify(token); err != nil || id != registered.ID {
		t.Errorf("token verifies to %d, %v", id, err)
	}
}

func TestLoginFailuresLookIdentical(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	svc.Register(ctx, "Asha", "asha@example.com", "correct-horse")

	cases := map[string][2]string{
		"wrong password":        {"asha@example.com", "wrong-password"},
		"unknown email":         {"nobody@example.com", "correct-horse"},
		"empty password":        {"asha@example.com", ""},
		"password over 72 byte": {"asha@example.com", strings.Repeat("a", 73)},
	}
	for name, c := range cases {
		_, token, err := svc.Login(ctx, c[0], c[1])
		if !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("%s: err = %v, want ErrInvalidCredentials", name, err)
		}
		if token != "" {
			t.Errorf("%s: a token was issued", name)
		}
	}
}

func TestUserLookup(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	u, _, _ := svc.Register(ctx, "Asha", "asha@example.com", "correct-horse")

	got, err := svc.User(ctx, u.ID)
	if err != nil || got.Email != "asha@example.com" {
		t.Errorf("User = %+v, %v", got, err)
	}
	if _, err := svc.User(ctx, 9999); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: err = %v, want ErrNotFound", err)
	}
}

func TestSQLInjectionInEmailIsHarmless(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()
	svc.Register(ctx, "Asha", "asha@example.com", "correct-horse")

	_, _, err := svc.Login(ctx, "' OR '1'='1", "anything")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("err = %v, want ErrInvalidCredentials", err)
	}
	var n int
	db.QueryRow(`SELECT COUNT(1) FROM users`).Scan(&n)
	if n != 1 {
		t.Errorf("users table changed: %d rows", n)
	}
}
