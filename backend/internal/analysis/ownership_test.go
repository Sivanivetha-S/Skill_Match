package analysis

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"skillmatch/internal/auth"
	"skillmatch/internal/database"
)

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

func mustExec(t *testing.T, db *sql.DB, query string, args ...any) int64 {
	t.Helper()
	res, err := db.Exec(query, args...)
	if err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
	id, _ := res.LastInsertId()
	return id
}

func addUser(t *testing.T, db *sql.DB, email string) int64 {
	return mustExec(t, db, `INSERT INTO users (email, password_hash, full_name) VALUES (?, 'x', 'Test')`, email)
}

// addAnalysis inserts a resume, a job description and an analysis row.
// Exactly one of userID (non-zero) or guest (non-nil) should be given.
func addAnalysis(t *testing.T, db *sql.DB, publicID string, userID int64, guest *auth.GuestToken) {
	t.Helper()
	text := strings.Repeat("a", 100)
	var uid any
	if userID != 0 {
		uid = userID
	}
	resumeID := mustExec(t, db, `INSERT INTO resumes (user_id, original_filename, extracted_text, char_count) VALUES (?, 'cv.pdf', ?, 100)`, uid, text)
	jobID := mustExec(t, db, `INSERT INTO job_descriptions (user_id, title, description_text) VALUES (?, 'Dev', ?)`, uid, text)

	if guest != nil {
		mustExec(t, db, `INSERT INTO analyses (public_id, guest_token_hash, expires_at, resume_id, job_description_id) VALUES (?, ?, ?, ?, ?)`,
			publicID, guest.Hash, database.FormatTime(guest.ExpiresAt), resumeID, jobID)
		return
	}
	mustExec(t, db, `INSERT INTO analyses (public_id, user_id, resume_id, job_description_id) VALUES (?, ?, ?, ?)`,
		publicID, userID, resumeID, jobID)
}

func TestOwnedIDForUsers(t *testing.T) {
	db := newTestDB(t)
	owner := addUser(t, db, "owner@example.com")
	other := addUser(t, db, "other@example.com")
	addAnalysis(t, db, "pub-1", owner, nil)
	ctx, now := context.Background(), time.Now()

	if id, err := OwnedID(ctx, db, "pub-1", auth.Identity{UserID: owner}, now); err != nil || id == 0 {
		t.Errorf("owner: id=%d err=%v", id, err)
	}
	if _, err := OwnedID(ctx, db, "pub-1", auth.Identity{UserID: other}, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user: err = %v, want ErrNotFound", err)
	}
	if _, err := OwnedID(ctx, db, "does-not-exist", auth.Identity{UserID: owner}, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: err = %v, want ErrNotFound", err)
	}
}

func TestOwnedIDForGuests(t *testing.T) {
	db := newTestDB(t)
	now := time.Now()
	guest, _ := auth.NewGuestToken(now)
	addAnalysis(t, db, "guest-1", 0, &guest)
	ctx := context.Background()

	owner := auth.Identity{GuestTokenHash: guest.Hash}
	if id, err := OwnedID(ctx, db, "guest-1", owner, now); err != nil || id == 0 {
		t.Errorf("guest owner: id=%d err=%v", id, err)
	}

	stranger, _ := auth.NewGuestToken(now)
	if _, err := OwnedID(ctx, db, "guest-1", auth.Identity{GuestTokenHash: stranger.Hash}, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("other guest: err = %v, want ErrNotFound", err)
	}
	// Possessing the raw token is not enough without hashing it: the DB stores only the hash.
	if _, err := OwnedID(ctx, db, "guest-1", auth.Identity{GuestTokenHash: guest.Value}, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("raw token used as hash: err = %v, want ErrNotFound", err)
	}
}

func TestOwnedIDGuestExpiry(t *testing.T) {
	db := newTestDB(t)
	now := time.Now()
	guest, _ := auth.NewGuestToken(now)
	addAnalysis(t, db, "guest-1", 0, &guest)
	id := auth.Identity{GuestTokenHash: guest.Hash}

	if _, err := OwnedID(context.Background(), db, "guest-1", id, now.Add(23*time.Hour)); err != nil {
		t.Errorf("at 23h the guest analysis should still be readable: %v", err)
	}
	// Even before the hourly cleanup deletes the row, an expired analysis is not served.
	if _, err := OwnedID(context.Background(), db, "guest-1", id, now.Add(25*time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Errorf("at 25h: err = %v, want ErrNotFound", err)
	}
}

func TestOwnedIDAnonymousAndCrossType(t *testing.T) {
	db := newTestDB(t)
	now := time.Now()
	user := addUser(t, db, "u@example.com")
	addAnalysis(t, db, "user-1", user, nil)
	guest, _ := auth.NewGuestToken(now)
	addAnalysis(t, db, "guest-1", 0, &guest)
	ctx := context.Background()

	if _, err := OwnedID(ctx, db, "user-1", auth.Identity{}, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("anonymous on user analysis: %v", err)
	}
	if _, err := OwnedID(ctx, db, "guest-1", auth.Identity{}, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("anonymous on guest analysis: %v", err)
	}
	if _, err := OwnedID(ctx, db, "guest-1", auth.Identity{UserID: user}, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("registered user on a guest analysis: %v", err)
	}
	if _, err := OwnedID(ctx, db, "user-1", auth.Identity{GuestTokenHash: guest.Hash}, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("guest on a user analysis: %v", err)
	}
}
