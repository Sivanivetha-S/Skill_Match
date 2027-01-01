package main

import (
	"log"
	"net/http"

	"skillmatch/internal/auth"
	"skillmatch/internal/config"
	"skillmatch/internal/handlers"
	"skillmatch/internal/middleware"
)

// routerDeps lists everything the router needs. Tests build their own with
// a temporary database and a fast password cost.
type routerDeps struct {
	DB          handlers.Pinger
	Config      config.Config
	Auth        *auth.Service
	Tokens      *auth.TokenManager
	AuthLimiter *middleware.RateLimiter // shared by register and login
	Logger      *log.Logger
}

// newRouter registers all routes and wraps them in the global middleware.
func newRouter(d routerDeps) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", handlers.Health(d.DB))

	// Authentication (design: /api/v1/auth/...).
	authHandler := handlers.NewAuthHandler(d.Auth)
	requireUser := middleware.RequireUser(d.Tokens)

	mux.Handle("POST /api/v1/auth/register", d.AuthLimiter.Limit(http.HandlerFunc(authHandler.Register)))
	mux.Handle("POST /api/v1/auth/login", d.AuthLimiter.Limit(http.HandlerFunc(authHandler.Login)))
	mux.Handle("GET /api/v1/auth/me", requireUser(http.HandlerFunc(authHandler.Me)))

	// Middleware order: the first one listed is the outermost layer.
	// Logging wraps CORS so rejected preflight requests are logged too.
	var handler http.Handler = mux
	handler = middleware.CORS(d.Config.AllowedOrigins)(handler)
	handler = middleware.Logging(d.Logger)(handler)
	return handler
}
