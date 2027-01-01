package middleware

import (
	"errors"
	"net/http"
	"strings"

	"skillmatch/internal/auth"
	"skillmatch/internal/handlers"
)

// GuestTokenHeader is the header a guest's browser sends with every request.
const GuestTokenHeader = "X-Guest-Token"

// RequireUser allows only logged-in users ("User" mode in the API docs).
// It rejects missing, malformed, expired or wrongly signed tokens with 401.
func RequireUser(tokens *auth.TokenManager) func(http.Handler) http.Handler {
	return authenticate(tokens, modeUser)
}

// OptionalUser lets anonymous visitors through but still rejects a bad token
// ("User or none" mode). Handlers check auth.FromContext to see who it is.
func OptionalUser(tokens *auth.TokenManager) func(http.Handler) http.Handler {
	return authenticate(tokens, modeOptional)
}

// UserOrGuest accepts a valid JWT or a well-formed X-Guest-Token ("User or Guest" mode).
// The middleware only checks the token's format. Whether that guest really
// owns the requested record is decided by analysis.OwnedID.
func UserOrGuest(tokens *auth.TokenManager) func(http.Handler) http.Handler {
	return authenticate(tokens, modeUserOrGuest)
}

type mode int

const (
	modeUser mode = iota
	modeOptional
	modeUserOrGuest
)

func authenticate(tokens *auth.TokenManager, m mode) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// A Bearer token always wins. If one is sent but is bad, we do NOT fall
			// back to guest or anonymous access: the client must fix or drop it.
			if header := r.Header.Get("Authorization"); header != "" {
				token, ok := bearerToken(header)
				if !ok {
					unauthorized(w, "Authorization header must be: Bearer <token>.")
					return
				}
				userID, err := tokens.Verify(token)
				switch {
				case errors.Is(err, auth.ErrExpiredToken):
					unauthorized(w, "Your session has expired. Please log in again.")
					return
				case err != nil:
					unauthorized(w, "Invalid authentication token.")
					return
				}
				serve(next, w, r, auth.Identity{UserID: userID})
				return
			}

			if m == modeUserOrGuest {
				if value := r.Header.Get(GuestTokenHeader); value != "" {
					if !auth.ValidGuestTokenFormat(value) {
						unauthorized(w, "Invalid guest token.")
						return
					}
					serve(next, w, r, auth.Identity{GuestTokenHash: auth.HashGuestToken(value)})
					return
				}
			}

			if m == modeOptional {
				next.ServeHTTP(w, r) // anonymous visitor
				return
			}
			unauthorized(w, "Authentication is required.")
		})
	}
}

func serve(next http.Handler, w http.ResponseWriter, r *http.Request, id auth.Identity) {
	next.ServeHTTP(w, r.WithContext(auth.WithIdentity(r.Context(), id)))
}

// bearerToken extracts the token from "Bearer <token>" (scheme is case-insensitive).
func bearerToken(header string) (string, bool) {
	scheme, token, found := strings.Cut(header, " ")
	token = strings.TrimSpace(token)
	if !found || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return "", false
	}
	return token, true
}

func unauthorized(w http.ResponseWriter, message string) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="skillmatch"`)
	handlers.WriteError(w, http.StatusUnauthorized, handlers.CodeUnauthorized, message)
}
