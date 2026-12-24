package api

import "net/http"

// HandlerReadiness reports whether the server is healthy and ready to serve requests.
func (s *Server) HandlerHealthz(w http.ResponseWriter, r *http.Request) {
	logger := s.Logger.With("handler", "handler_healthz")
	_ = RespondWithJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	logger.Info("server health checked")
}
