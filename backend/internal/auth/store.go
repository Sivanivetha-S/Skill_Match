package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"skillmatch/internal/models"
)

// Errors returned by Store and Service.
var (
	ErrEmailTaken         = errors.New("email already registered")
	ErrNotFound           = errors.New("user not found")
	ErrInvalidCredentials = errors.New("invalid email or password")
)

// Store runs the SQL for users. Every query is parameterized.
type Store struct {
	db *sql.DB
}

// NewStore returns a Store using db.
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// Create inserts a user. email must already be normalized (trimmed, lowercase).
// The UNIQUE constraint on users.email is the real duplicate check, so two
// simultaneous registrations cannot both succeed.
func (s *Store) Create(ctx context.Context, fullName, email, passwordHash string) (models.User, error) {
	var u models.User
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO users (email, password_hash, full_name) VALUES (?, ?, ?)
		 RETURNING id, email, full_name, created_at`,
		email, passwordHash, fullName,
	).Scan(&u.ID, &u.Email, &u.FullName, &u.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return models.User{}, ErrEmailTaken
		}
		return models.User{}, fmt.Errorf("insert user: %w", err)
	}
	return u, nil
}

// FindByEmail returns the user and the stored bcrypt hash for login checks.
// The hash is returned separately from models.User so it stays inside this package's callers.
func (s *Store) FindByEmail(ctx context.Context, email string) (models.User, string, error) {
	var (
		u    models.User
		hash string
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, email, full_name, created_at, password_hash FROM users WHERE email = ?`,
		email,
	).Scan(&u.ID, &u.Email, &u.FullName, &u.CreatedAt, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return models.User{}, "", ErrNotFound
	}
	if err != nil {
		return models.User{}, "", fmt.Errorf("find user by email: %w", err)
	}
	return u, hash, nil
}

// FindByID returns the user with the given id.
func (s *Store) FindByID(ctx context.Context, id int64) (models.User, error) {
	var u models.User
	err := s.db.QueryRowContext(ctx,
		`SELECT id, email, full_name, created_at FROM users WHERE id = ?`, id,
	).Scan(&u.ID, &u.Email, &u.FullName, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return models.User{}, ErrNotFound
	}
	if err != nil {
		return models.User{}, fmt.Errorf("find user by id: %w", err)
	}
	return u, nil
}

// isUniqueViolation reports whether err is SQLite's "UNIQUE constraint failed".
func isUniqueViolation(err error) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}
