package database

import "time"

// TimeLayout is the text format SQLite's CURRENT_TIMESTAMP produces (always UTC).
// Timestamps we write ourselves (such as guest expiry) must use the same format,
// otherwise comparing them as text in SQL (expires_at <= ?) would give wrong answers.
const TimeLayout = "2006-01-02 15:04:05"

// FormatTime converts t to the database text format in UTC.
func FormatTime(t time.Time) string {
	return t.UTC().Format(TimeLayout)
}
