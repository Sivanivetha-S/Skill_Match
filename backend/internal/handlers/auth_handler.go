package handlers

import (
	"errors"
	"net/http"

	"skillmatch/internal/auth"
	"skillmatch/internal/models"
	"skillmatch/internal/validation"
)

// AuthHandler serves register, login and "who am I".
type AuthHandler struct {
	svc *auth.Service
}

// NewAuthHandler returns an AuthHandler using svc.
func NewAuthHandler(svc *auth.Service) *AuthHandler { return &AuthHandler{svc: svc} }

type registerRequest struct {
	FullName string `json:"full_name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// authResponse matches the design: { "token": "...", "user": {...} }.
type authResponse struct {
	Token string      `json:"token"`
	User  models.User `json:"user"`
}

// Register handles POST /api/v1/auth/register.
func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if !DecodeJSON(w, r, &req) {
		return
	}

	v := validation.New()
	v.Length("full_name", req.FullName, 1, 100)
	v.Email("email", req.Email)
	v.Password("password", req.Password)
	if !v.Valid() {
		WriteValidationError(w, v.Errors())
		return
	}

	user, token, err := h.svc.Register(r.Context(), req.FullName, req.Email, req.Password)
	switch {
	case errors.Is(err, auth.ErrEmailTaken):
		WriteError(w, http.StatusConflict, CodeEmailTaken, "An account with this email already exists.")
	case err != nil:
		WriteInternalError(w, r, err)
	default:
		WriteJSON(w, http.StatusCreated, authResponse{Token: token, User: user})
	}
}

// Login handles POST /api/v1/auth/login.
// Password rules are not re-checked here: we only say whether the login worked.
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !DecodeJSON(w, r, &req) {
		return
	}

	v := validation.New()
	v.Required("email", req.Email)
	v.Required("password", req.Password)
	if !v.Valid() {
		WriteValidationError(w, v.Errors())
		return
	}

	user, token, err := h.svc.Login(r.Context(), req.Email, req.Password)
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		WriteError(w, http.StatusUnauthorized, CodeInvalidCredentials, "Invalid email or password.")
	case err != nil:
		WriteInternalError(w, r, err)
	default:
		WriteJSON(w, http.StatusOK, authResponse{Token: token, User: user})
	}
}

// Me handles GET /api/v1/auth/me. It must be wrapped in the RequireUser middleware.
// It loads the user from the database, so a token that belongs to a deleted
// account stops working here.
func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	identity := auth.FromContext(r.Context())
	if !identity.IsUser() {
		WriteError(w, http.StatusUnauthorized, CodeUnauthorized, "Authentication is required.")
		return
	}

	user, err := h.svc.User(r.Context(), identity.UserID)
	switch {
	case errors.Is(err, auth.ErrNotFound):
		WriteError(w, http.StatusUnauthorized, CodeUnauthorized, "This account no longer exists.")
	case err != nil:
		WriteInternalError(w, r, err)
	default:
		WriteJSON(w, http.StatusOK, map[string]models.User{"user": user})
	}
}
