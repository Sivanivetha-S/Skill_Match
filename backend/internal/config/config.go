// Package config reads application settings from environment variables.
package config

import (
	"os"
	"strings"
)

// Config holds the settings the server needs at start-up.
type Config struct {
	Port           string   // HTTP port, e.g. "8080"
	DatabasePath   string   // path to the SQLite file
	AllowedOrigins []string // browser origins allowed by CORS
}

// Load reads environment variables and falls back to safe defaults.
func Load() Config {
	return Config{
		Port:         getEnv("PORT", "8080"),
		DatabasePath: getEnv("DATABASE_PATH", "./data/skillmatch.db"),
		// Default is the Vite dev server. In production set this to your real site.
		AllowedOrigins: splitList(getEnv("CORS_ALLOWED_ORIGINS",
			"http://localhost:5173,http://127.0.0.1:5173")),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// splitList turns "a, b,,c" into ["a", "b", "c"].
func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
