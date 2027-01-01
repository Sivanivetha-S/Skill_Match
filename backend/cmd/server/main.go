package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"skillmatch/internal/auth"
	"skillmatch/internal/cleanup"
	"skillmatch/internal/config"
	"skillmatch/internal/database"
	"skillmatch/internal/middleware"
)

func main() {
	// Development convenience: read backend/.env if it exists. Real environment
	// variables take priority over the file.
	if err := config.LoadDotEnv(".env"); err != nil {
		log.Fatalf("read .env: %v", err)
	}
	cfg := config.Load()

	// Refuse to start without a strong JWT secret. There is no built-in default.
	tokens, err := auth.NewTokenManager(cfg.JWTSecret, auth.TokenTTL)
	if err != nil {
		log.Fatalf("auth: %v", err)
	}

	db, err := database.Connect(cfg.DatabasePath)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer db.Close()

	if err := database.Migrate(db); err != nil {
		log.Fatalf("migrations: %v", err)
	}
	log.Printf("database ready at %s", cfg.DatabasePath)

	authService, err := auth.NewService(auth.NewStore(db), tokens, auth.BcryptCost)
	if err != nil {
		log.Fatalf("auth: %v", err)
	}

	// Delete expired guest data now and then every hour.
	go cleanup.Run(context.Background(), db, time.Hour, auth.GuestRetention, log.Default())

	handler := newRouter(routerDeps{
		DB:          db,
		Config:      cfg,
		Auth:        authService,
		Tokens:      tokens,
		AuthLimiter: middleware.NewRateLimiter(10, 15*time.Minute), // design: 10 per 15 minutes
		Logger:      log.Default(),
	})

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
