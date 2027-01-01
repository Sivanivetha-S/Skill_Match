package cleanup

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"skillmatch/internal/database"
)

const retention = 24 * time.Hour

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
		t.Fatalf("exec: %v\n%s", err, query)
	}
	id, _ := res.LastInsertId()
	return id
}

func count(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(1) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// seed inserts a resume + job + analysis. created is the age of all three rows.
// guestExpires != nil makes it a guest analysis; otherwise userID owns it.
func seed(t *testing.T, db *sql.DB, publicID string, created time.Time, userID int64, guestExpires *time.Time, status string) {
	t.Helper()
	text := strings.Repeat("a", 100)
	c := database.FormatTime(created)
	var uid any
	if userID != 0 {
		uid = userID
	}
	resumeID := mustExec(t, db, `INSERT INTO resumes (user_id, original_filename, extracted_text, char_count, created_at) VALUES (?, 'cv.pdf', ?, 100, ?)`, uid, text, c)
	jobID := mustExec(t, db, `INSERT INTO job_descriptions (user_id, title, description_text, created_at) VALUES (?, 'Dev', ?, ?)`, uid, text, c)

	if guestExpires != nil {
		mustExec(t, db, `INSERT INTO analyses (public_id, guest_token_hash, expires_at, resume_id, job_description_id, status, created_at) VALUES (?, 'hash', ?, ?, ?, ?, ?)`,
			publicID, database.FormatTime(*guestExpires), resumeID, jobID, status, c)
		return
	}
	mustExec(t, db, `INSERT INTO analyses (public_id, user_id, resume_id, job_description_id, status, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		publicID, userID, resumeID, jobID, status, c)
}

func exists(t *testing.T, db *sql.DB, publicID string) bool {
	t.Helper()
	var n int
	db.QueryRow(`SELECT COUNT(1) FROM analyses WHERE public_id = ?`, publicID).Scan(&n)
	return n == 1
}

func TestPurgeDeletesExpiredGuestDataOnly(t *testing.T) {
	db := newTestDB(t)
	now := time.Now()
	user := mustExec(t, db, `INSERT INTO users (email, password_hash, full_name) VALUES ('u@example.com','x','U')`)

	expired := now.Add(-time.Hour)
	fresh := now.Add(23 * time.Hour)
	seed(t, db, "guest-expired", now.Add(-25*time.Hour), 0, &expired, "completed")
	seed(t, db, "guest-fresh", now.Add(-time.Hour), 0, &fresh, "completed")
	seed(t, db, "user-old", now.Add(-100*time.Hour), user, nil, "completed") // old, but a registered user keeps data

	// A skill result attached to the expired analysis must be removed with it.
	var expiredID int64
	db.QueryRow(`SELECT id FROM analyses WHERE public_id = 'guest-expired'`).Scan(&expiredID)
	mustExec(t, db, `INSERT INTO skill_results (analysis_id, skill_name, category, importance, status, explanation, weight, match_value)
		VALUES (?, 'Go', 'technical', 'required', 'MATCHED', 'why', 3, 1.0)`, expiredID)

	res, err := Purge(context.Background(), db, now, retention)
	if err != nil {
		t.Fatalf("Purge: %v", err)
	}

	if exists(t, db, "guest-expired") {
		t.Error("expired guest analysis was not deleted")
	}
	if !exists(t, db, "guest-fresh") {
		t.Error("unexpired guest analysis was deleted")
	}
	if !exists(t, db, "user-old") {
		t.Error("registered user's analysis was deleted")
	}
	if n := count(t, db, "skill_results"); n != 0 {
		t.Errorf("skill_results = %d, want 0 (cascade)", n)
	}
	// Remaining: guest-fresh and user-old, each with one resume and one job.
	if r, j := count(t, db, "resumes"), count(t, db, "job_descriptions"); r != 2 || j != 2 {
		t.Errorf("resumes=%d jobs=%d, want 2 and 2", r, j)
	}
	if res.Analyses != 1 || res.Resumes != 1 || res.Jobs != 1 {
		t.Errorf("result = %+v, want 1 analysis, 1 resume, 1 job", res)
	}
}

func TestPurgeFailedAnalyses(t *testing.T) {
	db := newTestDB(t)
	now := time.Now()
	user := mustExec(t, db, `INSERT INTO users (email, password_hash, full_name) VALUES ('u@example.com','x','U')`)

	seed(t, db, "failed-old", now.Add(-30*time.Hour), user, nil, "failed")
	seed(t, db, "failed-new", now.Add(-time.Hour), user, nil, "failed")
	seed(t, db, "done-old", now.Add(-30*time.Hour), user, nil, "completed")

	if _, err := Purge(context.Background(), db, now, retention); err != nil {
		t.Fatal(err)
	}
	if exists(t, db, "failed-old") {
		t.Error("old failed analysis was kept")
	}
	if !exists(t, db, "failed-new") || !exists(t, db, "done-old") {
		t.Error("a recent failed or completed analysis was deleted")
	}
	// The old failed analysis' resume and job become orphans and are removed.
	if r, j := count(t, db, "resumes"), count(t, db, "job_descriptions"); r != 2 || j != 2 {
		t.Errorf("resumes=%d jobs=%d, want 2 and 2", r, j)
	}
}

func TestPurgeKeepsNewOrphansThatMayStillBeLinked(t *testing.T) {
	db := newTestDB(t)
	text := strings.Repeat("a", 100)
	// Just created, not yet linked to an analysis (an upload in progress).
	mustExec(t, db, `INSERT INTO resumes (original_filename, extracted_text, char_count) VALUES ('cv.pdf', ?, 100)`, text)

	if _, err := Purge(context.Background(), db, time.Now(), retention); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, "resumes"); n != 1 {
		t.Errorf("a brand-new resume was deleted (resumes=%d)", n)
	}
}

func TestPurgeIsRepeatableAndEmptyDBSafe(t *testing.T) {
	db := newTestDB(t)
	for i := 0; i < 2; i++ {
		res, err := Purge(context.Background(), db, time.Now(), retention)
		if err != nil || res != (Result{}) {
			t.Errorf("run %d: res=%+v err=%v", i, res, err)
		}
	}
}

func TestPurgeUsesRetentionWindow(t *testing.T) {
	db := newTestDB(t)
	now := time.Now()
	expiresSoon := now.Add(time.Hour)
	seed(t, db, "guest", now.Add(-23*time.Hour), 0, &expiresSoon, "completed")

	// 25 hours later the row must be gone: this is the 24-hour rule in action.
	if _, err := Purge(context.Background(), db, now.Add(25*time.Hour), retention); err != nil {
		t.Fatal(err)
	}
	if exists(t, db, "guest") {
		t.Error("guest analysis survived past 24 hours")
	}
}
