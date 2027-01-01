// Package auth handles accounts, passwords, JWT login tokens and guest tokens.
package auth

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	// TokenTTL is how long a login token stays valid (design: 24 hours).
	TokenTTL = 24 * time.Hour

	// MinSecretLength is the shortest JWT secret we accept. HS256 needs a long random key.
	MinSecretLength = 32

	issuer = "skillmatch"
)

// Errors returned by TokenManager.Verify. Handlers map both to 401.
var (
	ErrInvalidToken = errors.New("invalid token")
	ErrExpiredToken = errors.New("token expired")
)

// TokenManager creates and checks JWT login tokens.
//
// A JWT is three base64 parts: header.payload.signature. The signature is made
// with our secret, so nobody can change the payload (for example the user id)
// without the server noticing.
type TokenManager struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time // replaced in tests to simulate time passing
}

// NewTokenManager checks the secret and returns a manager.
func NewTokenManager(secret string, ttl time.Duration) (*TokenManager, error) {
	if len(secret) < MinSecretLength {
		return nil, fmt.Errorf("JWT_SECRET must be set and at least %d characters long", MinSecretLength)
	}
	if ttl <= 0 {
		return nil, errors.New("token lifetime must be positive")
	}
	return &TokenManager{secret: []byte(secret), ttl: ttl, now: time.Now}, nil
}

// WithClock returns a copy of m that reads the time from now.
// Tests use it to simulate time passing (for example, an expired token).
func (m *TokenManager) WithClock(now func() time.Time) *TokenManager {
	c := *m
	c.now = now
	return &c
}

// Issue creates a signed token for userID. The payload holds only the user id,
// expiry and issue time. No email or name, so nothing personal sits in the token.
func (m *TokenManager) Issue(userID int64) (string, error) {
	now := m.now()
	claims := jwt.RegisteredClaims{
		Issuer:    issuer,
		Subject:   strconv.FormatInt(userID, 10),
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(m.ttl)),
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(m.secret)
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}
	return signed, nil
}

// Verify checks signature, algorithm, issuer and expiry, and returns the user id.
//
// Security notes:
//   - Only HS256 is accepted. This blocks the "alg: none" trick and
//     algorithm-confusion attacks.
//   - An expiry claim is required, so a token can never live forever.
func (m *TokenManager) Verify(tokenString string) (int64, error) {
	var claims jwt.RegisteredClaims
	_, err := jwt.ParseWithClaims(tokenString, &claims,
		func(*jwt.Token) (any, error) { return m.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithIssuer(issuer),
		jwt.WithIssuedAt(),
		jwt.WithTimeFunc(m.now),
	)
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return 0, ErrExpiredToken
		}
		return 0, ErrInvalidToken
	}

	id, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil || id <= 0 {
		return 0, ErrInvalidToken
	}
	return id, nil
}
