package main

import (
	"log"
	"net/http"
	"time"

	"skillmatch/internal/config"
	"skillmatch/internal/database"
	"skillmatch/internal/handlers"
	"skillmatch/internal/middleware"
)

func main() {
	cfg := config.Load()

	db, err := database.Connect(cfg.DatabasePath)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer db.Close()

	if err := database.Migrate(db); err != nil {
		log.Fatalf("migrations: %v", err)
	}
	log.Printf("database ready at %s", cfg.DatabasePath)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", handlers.Health(db))

	// Middleware order: the first one listed is the outermost layer.
	// Logging wraps CORS so rejected preflight requests are logged too.
	var handler http.Handler = mux
	handler = middleware.CORS(cfg.AllowedOrigins)(handler)
	handler = middleware.Logging(log.Default())(handler)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	log.Printf("SkillMatch AI backend listening on :%s (CORS origins: %v)", cfg.Port, cfg.AllowedOrigins)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}
