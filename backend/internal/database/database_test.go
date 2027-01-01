package database

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// newTestDB creates a fresh, migrated SQLite file in a temp folder.
func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := Connect(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return db
}

func TestMigrateCreatesAllTables(t *testing.T) {
	db := newTestDB(t)
	for _, table := range []string{
		"users", "resumes", "job_descriptions", "analyses",
		"skill_results", "roadmaps", "schema_migrations",
	} {
		var name string
		err := db.QueryRow(
			`SELECT name FROM sqlite_master WHERE type='table' AND name = ?`, table,
		).Scan(&name)
		if err != nil {
			t.Errorf("table %q missing: %v", table, err)
		}
	}
}

func TestMigrateIsRepeatable(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("second Migrate failed: %v", err)
	}
	var count int
	db.QueryRow(`SELECT COUNT(1) FROM schema_migrations`).Scan(&count)
	if count != 1 {
		t.Errorf("schema_migrations rows = %d, want 1", count)
	}
}

func TestForeignKeysAreEnforced(t *testing.T) {
	db := newTestDB(t)

	var fk int
	db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk)
	if fk != 1 {
		t.Fatalf("PRAGMA foreign_keys = %d, want 1", fk)
	}

	// A resume that points to a user who does not exist must be rejected.
	_, err := db.Exec(`INSERT INTO resumes (user_id, original_filename, extracted_text, char_count)
		VALUES (999, 'cv.pdf', ?, 100)`, strings.Repeat("a", 100))
	if err == nil {
		t.Error("insert with unknown user_id succeeded, want foreign key error")
	}
}

func TestAnalysisNeedsExactlyOneOwner(t *testing.T) {
	db := newTestDB(t)
	resumeID, jobID := insertResumeAndJob(t, db)

	// No user and no guest token: violates the owner CHECK.
	_, err := db.Exec(`INSERT INTO analyses (public_id, resume_id, job_description_id)
		VALUES ('a1', ?, ?)`, resumeID, jobID)
	if err == nil {
		t.Error("analysis with no owner was accepted, want CHECK error")
	}

	// A valid guest analysis is accepted.
	_, err = db.Exec(`INSERT INTO analyses (public_id, guest_token_hash, expires_at, resume_id, job_description_id)
		VALUES ('a2', 'hash', datetime('now','+24 hours'), ?, ?)`, resumeID, jobID)
	if err != nil {
		t.Errorf("valid guest analysis rejected: %v", err)
	}
}

func TestDeletingUserCascades(t *testing.T) {
	db := newTestDB(t)

	res, err := db.Exec(`INSERT INTO users (email, password_hash, full_name) VALUES ('a@b.com','x','Asha')`)
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}
	userID, _ := res.LastInsertId()

	text := strings.Repeat("a", 100)
	r, err := db.Exec(`INSERT INTO resumes (user_id, original_filename, extracted_text, char_count)
		VALUES (?, 'cv.pdf', ?, 100)`, userID, text)
	if err != nil {
		t.Fatalf("insert resume: %v", err)
	}
	resumeID, _ := r.LastInsertId()
	j, err := db.Exec(`INSERT INTO job_descriptions (user_id, title, description_text)
		VALUES (?, 'Dev', ?)`, userID, text)
	if err != nil {
		t.Fatalf("insert job: %v", err)
	}
	jobID, _ := j.LastInsertId()
	if _, err := db.Exec(`INSERT INTO analyses (public_id, user_id, resume_id, job_description_id)
		VALUES ('a1', ?, ?, ?)`, userID, resumeID, jobID); err != nil {
		t.Fatalf("insert analysis: %v", err)
	}

	if _, err := db.Exec(`DELETE FROM users WHERE id = ?`, userID); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	for _, table := range []string{"resumes", "job_descriptions", "analyses"} {
		var n int
		db.QueryRow(`SELECT COUNT(1) FROM ` + table).Scan(&n)
		if n != 0 {
			t.Errorf("%s has %d rows after user deletion, want 0", table, n)
		}
	}
}

// insertResumeAndJob adds one guest resume and one guest job description.
func insertResumeAndJob(t *testing.T, db *sql.DB) (int64, int64) {
	t.Helper()
	text := strings.Repeat("a", 100)
	r, err := db.Exec(`INSERT INTO resumes (original_filename, extracted_text, char_count)
		VALUES ('cv.pdf', ?, 100)`, text)
	if err != nil {
		t.Fatalf("insert resume: %v", err)
	}
	j, err := db.Exec(`INSERT INTO job_descriptions (title, description_text) VALUES ('Dev', ?)`, text)
	if err != nil {
		t.Fatalf("insert job: %v", err)
	}
	rid, _ := r.LastInsertId()
	jid, _ := j.LastInsertId()
	return rid, jid
}
