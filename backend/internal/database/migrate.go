package database

import (
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"log"
)

// The .sql files are compiled into the Go binary, so the server does not
// depend on the current working directory to find them (useful in Docker).
//
//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrate applies every migration that has not been applied yet.
//
// How it works:
//  1. A table called schema_migrations remembers which files already ran.
//  2. Files run in filename order (001_..., 002_...).
//  3. Each file runs inside a transaction together with its bookkeeping row,
//     so a failed migration leaves nothing half-applied.
//
// Running Migrate twice is safe: applied files are skipped.
func Migrate(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version    TEXT PRIMARY KEY,
		applied_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`)
	if err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	entries, err := fs.ReadDir(migrationFiles, "migrations") // returned sorted by name
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}

	for _, entry := range entries {
		version := entry.Name()

		var count int
		if err := db.QueryRow(
			`SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, version,
		).Scan(&count); err != nil {
			return fmt.Errorf("check migration %s: %w", version, err)
		}
		if count > 0 {
			continue
		}

		content, err := migrationFiles.ReadFile("migrations/" + version)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", version, err)
		}

		if err := applyMigration(db, version, string(content)); err != nil {
			return err
		}
		log.Printf("applied migration %s", version)
	}
	return nil
}

func applyMigration(db *sql.DB, version, sqlText string) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin migration %s: %w", version, err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	if _, err := tx.Exec(sqlText); err != nil {
		return fmt.Errorf("run migration %s: %w", version, err)
	}
	if _, err := tx.Exec(`INSERT INTO schema_migrations (version) VALUES (?)`, version); err != nil {
		return fmt.Errorf("record migration %s: %w", version, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration %s: %w", version, err)
	}
	return nil
}
