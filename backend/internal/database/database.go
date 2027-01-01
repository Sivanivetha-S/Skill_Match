// Package database opens the SQLite connection and runs migrations.
package database

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// Connect opens the SQLite file at path and checks that it works.
//
// The _pragma options run on EVERY new connection in Go's connection pool.
// This matters because SQLite settings such as foreign_keys are per connection.
//   - foreign_keys(1): enforce FOREIGN KEY rules (off by default in SQLite)
//   - busy_timeout(5000): wait up to 5s instead of failing when the DB is locked
//   - journal_mode(WAL): allows reads while a write is happening
func Connect(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}

	dsn := path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect to database: %w", err)
	}

	return db, nil
}
