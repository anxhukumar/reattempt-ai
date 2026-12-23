package api

import (
	"log/slog"
	"net/http"

	"github.com/anxhukumar/reattempt-ai/internal/config"
)

// Server holds the dependencies required by HTTP handlers.
type Server struct {
	Cfg    *config.Config
	Logger *slog.Logger
}

// NewServer creates and returns a new Server.
func NewServer(cfg *config.Config, logger *slog.Logger) *Server {
	return &Server{
		Cfg:    cfg,
		Logger: logger,
	}
}

// Routes registers the HTTP routes and returns the HTTP handler.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	// mux.HandleFunc("GET /api/healthz", )

	return mux
}
