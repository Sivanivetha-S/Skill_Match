package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"time"
)

const (
	// GuestRetention is how long guest data is kept (design: 24 hours).
	GuestRetention = 24 * time.Hour

	guestTokenBytes = 32 // 256 bits of randomness
)

// GuestToken is a random secret that proves "I created this guest analysis".
//
// How guest ownership works (see docs/SYSTEM_DESIGN.md):
//  1. When a guest creates an analysis, the server makes a GuestToken.
//  2. The server stores only Hash in analyses.guest_token_hash, plus expires_at.
//  3. The raw Value is sent to the browser once. The server cannot recover it later.
//  4. The browser sends it back in the X-Guest-Token header. The server hashes
//     it and looks for a row with that hash that has not expired.
//
// So a database leak does not reveal usable guest tokens.
type GuestToken struct {
	Value     string    // raw token, sent to the browser once
	Hash      string    // SHA-256 hex, stored in the database
	ExpiresAt time.Time // when the guest data must be gone
}

// NewGuestToken creates a fresh token that expires GuestRetention after now.
func NewGuestToken(now time.Time) (GuestToken, error) {
	raw := make([]byte, guestTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return GuestToken{}, fmt.Errorf("generate guest token: %w", err)
	}
	value := base64.RawURLEncoding.EncodeToString(raw)
	return GuestToken{
		Value:     value,
		Hash:      HashGuestToken(value),
		ExpiresAt: now.Add(GuestRetention),
	}, nil
}

// HashGuestToken returns the SHA-256 hex digest of a raw token.
// SHA-256 is enough here (unlike passwords) because the token is 256 random bits,
// so there is nothing to guess.
func HashGuestToken(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// ValidGuestTokenFormat reports whether value looks like a token we could have
// issued. This rejects junk cheaply before any database work.
func ValidGuestTokenFormat(value string) bool {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	return err == nil && len(raw) == guestTokenBytes
}
