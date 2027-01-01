package handlers

import (
	"context"
	"log"
	"net/http"
)

// Pinger is the small part of *sql.DB that the health check needs.
// Using an interface lets tests pass in a fake database.
type Pinger interface {
	PingContext(ctx context.Context) error
}

// Health reports whether the server and the database are working.
func Health(db Pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := db.PingContext(r.Context()); err != nil {
			log.Printf("health check: database ping failed: %v", err)
			WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unhealthy", "database": "down"})
			return
		}
		WriteJSON(w, http.StatusOK, map[string]string{"status": "ok", "database": "up"})
	}
}
