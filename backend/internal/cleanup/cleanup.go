// Package cleanup deletes data that has passed its retention period.
package cleanup

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

	"skillmatch/internal/database"
)

// Result says how many rows one purge removed.
type Result struct {
	Analyses int64
	Resumes  int64
	Jobs     int64
}

// Purge deletes expired data. It runs in one transaction, so it either
// finishes completely or changes nothing.
//
// Rules (docs/SYSTEM_DESIGN.md, retention policy):
//  1. Guest analyses whose expires_at has passed are deleted. Their skill
//     results and roadmaps go with them (ON DELETE CASCADE).
//  2. Failed analyses older than the retention period are deleted.
//  3. Resumes and job descriptions that no analysis uses any more, and are older
//     than the retention period, are deleted. The age check protects rows that
//     were just created and are about to be linked to an analysis.
func Purge(ctx context.Context, db *sql.DB, now time.Time, retention time.Duration) (Result, error) {
	var res Result
	nowText := database.FormatTime(now)
	cutoff := database.FormatTime(now.Add(-retention))

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return res, fmt.Errorf("begin cleanup: %w", err)
	}
	defer tx.Rollback() // no-op after Commit

	steps := []struct {
		name  string
		out   *int64
		query string
		args  []any
	}{
		{"expired guest analyses", &res.Analyses,
			`DELETE FROM analyses WHERE expires_at IS NOT NULL AND expires_at <= ?`, []any{nowText}},
		{"old failed analyses", &res.Analyses,
			`DELETE FROM analyses WHERE status = 'failed' AND created_at <= ?`, []any{cutoff}},
		{"orphaned resumes", &res.Resumes,
			`DELETE FROM resumes WHERE created_at <= ?
			   AND NOT EXISTS (SELECT 1 FROM analyses a WHERE a.resume_id = resumes.id)`, []any{cutoff}},
		{"orphaned job descriptions", &res.Jobs,
			`DELETE FROM job_descriptions WHERE created_at <= ?
			   AND NOT EXISTS (SELECT 1 FROM analyses a WHERE a.job_description_id = job_descriptions.id)`, []any{cutoff}},
	}
	for _, step := range steps {
		r, err := tx.ExecContext(ctx, step.query, step.args...)
		if err != nil {
			return Result{}, fmt.Errorf("delete %s: %w", step.name, err)
		}
		n, _ := r.RowsAffected()
		*step.out += n
	}

	if err := tx.Commit(); err != nil {
		return Result{}, fmt.Errorf("commit cleanup: %w", err)
	}
	return res, nil
}

// Run purges once immediately and then every interval until ctx is cancelled.
// Failures are logged and the next run tries again.
func Run(ctx context.Context, db *sql.DB, interval, retention time.Duration, logger *log.Logger) {
	purgeAndLog := func() {
		res, err := Purge(ctx, db, time.Now(), retention)
		if err != nil {
			logger.Printf("cleanup failed: %v", err)
			return
		}
		if res != (Result{}) {
			logger.Printf("cleanup removed %d analyses, %d resumes, %d job descriptions",
				res.Analyses, res.Resumes, res.Jobs)
		}
	}

	purgeAndLog()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			purgeAndLog()
		}
	}
}
