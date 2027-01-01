// Package config reads application settings from environment variables.
package config

import (
	"bufio"
	"os"
	"strings"
)

// Config holds the settings the server needs at start-up.
type Config struct {
	Port           string   // HTTP port, e.g. "8080"
	DatabasePath   string   // path to the SQLite file
	AllowedOrigins []string // browser origins allowed by CORS
	JWTSecret      string   // key used to sign login tokens; no default on purpose
}

// Load reads environment variables and falls back to safe defaults.
// JWTSecret has no default: a built-in secret would be public knowledge.
// The auth package refuses to start if it is missing or too short.
func Load() Config {
	return Config{
		Port:         getEnv("PORT", "8080"),
		DatabasePath: getEnv("DATABASE_PATH", "./data/skillmatch.db"),
		// Default is the Vite dev server. In production set this to your real site.
		AllowedOrigins: splitList(getEnv("CORS_ALLOWED_ORIGINS",
			"http://localhost:5173,http://127.0.0.1:5173")),
		JWTSecret: os.Getenv("JWT_SECRET"),
	}
}

// LoadDotEnv reads KEY=VALUE lines from a local .env file into the process
// environment. It is meant for development convenience only.
//
// Real environment variables always win: a variable that is already set is
// not overwritten. A missing file is not an error.
func LoadDotEnv(path string) error {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")

		key, value, found := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !found || key == "" {
			continue
		}
		value = unquote(strings.TrimSpace(value))

		if os.Getenv(key) == "" {
			if err := os.Setenv(key, value); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}

// unquote removes one pair of matching surrounding quotes.
func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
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
