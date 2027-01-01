package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"skillmatch/internal/models"
)

// BcryptCost is the work factor for password hashing (design: 12).
// Each +1 doubles the time, which makes password guessing slower for attackers.
const BcryptCost = 12

// maxPasswordBytes is bcrypt's hard limit; longer inputs are never valid.
const maxPasswordBytes = 72

// Service contains the register and login rules.
type Service struct {
	store  *Store
	tokens *TokenManager
	cost   int
	// dummyHash lets Login spend the same time for unknown emails as for known ones.
	dummyHash []byte
}

// NewService builds a Service. Tests pass bcrypt.MinCost to stay fast.
func NewService(store *Store, tokens *TokenManager, bcryptCost int) (*Service, error) {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return nil, fmt.Errorf("prepare service: %w", err)
	}
	dummy, err := bcrypt.GenerateFromPassword(random, bcryptCost)
	if err != nil {
		return nil, fmt.Errorf("prepare service: %w", err)
	}
	return &Service{store: store, tokens: tokens, cost: bcryptCost, dummyHash: dummy}, nil
}

// NormalizeEmail trims spaces and lowercases, so "Asha@X.com " and "asha@x.com" are one account.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// Register creates an account and returns it with a login token.
// Inputs must already be validated by the handler.
func (s *Service) Register(ctx context.Context, fullName, email, password string) (models.User, string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.cost)
	if err != nil {
		return models.User{}, "", fmt.Errorf("hash password: %w", err)
	}

	user, err := s.store.Create(ctx, strings.TrimSpace(fullName), NormalizeEmail(email), string(hash))
	if err != nil {
		return models.User{}, "", err
	}

	token, err := s.tokens.Issue(user.ID)
	if err != nil {
		return models.User{}, "", err
	}
	return user, token, nil
}

// Login checks the password and returns the user with a login token.
//
// Unknown email and wrong password both return ErrInvalidCredentials, and both
// take about the same time, so an attacker cannot use the response to find
// out which emails are registered.
func (s *Service) Login(ctx context.Context, email, password string) (models.User, string, error) {
	user, hash, err := s.store.FindByEmail(ctx, NormalizeEmail(email))
	if errors.Is(err, ErrNotFound) {
		bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password)) // result ignored on purpose
		return models.User{}, "", ErrInvalidCredentials
	}
	if err != nil {
		return models.User{}, "", err
	}

	if len(password) > maxPasswordBytes ||
		bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return models.User{}, "", ErrInvalidCredentials
	}

	token, err := s.tokens.Issue(user.ID)
	if err != nil {
		return models.User{}, "", err
	}
	return user, token, nil
}

// User returns the account with the given id (used by GET /auth/me).
func (s *Service) User(ctx context.Context, id int64) (models.User, error) {
	return s.store.FindByID(ctx, id)
}
