package api

import (
	"log/slog"
	"net/http"

	"github.com/anxhukumar/reattempt-ai/internal/config"
	"github.com/anxhukumar/reattempt-ai/internal/store"
	"github.com/anxhukumar/reattempt-ai/internal/tms"
)

// Server holds the dependencies required by HTTP handlers.
type Server struct {
	Cfg    *config.Config
	Logger *slog.Logger
	Store  *store.Store
	Syncer *tms.Syncer
}

// NewServer creates and returns a new Server.
func NewServer(cfg *config.Config, logger *slog.Logger, store *store.Store, syncer *tms.Syncer) *Server {
	return &Server{
		Cfg:    cfg,
		Logger: logger,
		Store:  store,
		Syncer: syncer,
	}
}

// Routes registers the HTTP routes and returns the HTTP handler.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/healthz", s.HandlerHealthz)
	mux.HandleFunc("POST /webhooks/tms", s.HandlerTMSWebhook)

	return mux
}
