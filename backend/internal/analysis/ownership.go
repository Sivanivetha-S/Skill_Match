// Package analysis will hold the resume-vs-job analysis logic.
// For now it contains only the ownership check that protects analysis records.
package analysis

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"skillmatch/internal/auth"
	"skillmatch/internal/database"
)

// ErrNotFound is returned when an analysis does not exist, belongs to someone
// else, or has expired. The cases are deliberately not distinguished, so an
// attacker cannot probe which analysis ids exist (design: answer 404 for all).
var ErrNotFound = errors.New("analysis not found")

// OwnedID returns the internal row id of the analysis with publicID, but only
// if identity owns it:
//   - a registered user owns rows whose user_id equals theirs;
//   - a guest owns rows whose guest_token_hash matches and that have not expired.
//
// An anonymous identity owns nothing. Every handler that reads or deletes an
// analysis must call this first. The user id always comes from the verified JWT,
// never from the request body.
func OwnedID(ctx context.Context, db *sql.DB, publicID string, identity auth.Identity, now time.Time) (int64, error) {
	var (
		query string
		args  []any
	)
	switch {
	case identity.IsUser():
		query = `SELECT id FROM analyses WHERE public_id = ? AND user_id = ?`
		args = []any{publicID, identity.UserID}
	case identity.IsGuest():
		query = `SELECT id FROM analyses WHERE public_id = ? AND guest_token_hash = ? AND expires_at > ?`
		args = []any{publicID, identity.GuestTokenHash, database.FormatTime(now)}
	default:
		return 0, ErrNotFound
	}

	var id int64
	err := db.QueryRowContext(ctx, query, args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("check analysis ownership: %w", err)
	}
	return id, nil
}
