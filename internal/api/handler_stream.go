package api

import (
	"fmt"
	"net/http"
	"time"

	"github.com/anxhukumar/reattempt-ai/internal/realtime"
)

func (s *Server) HandlerConversationStream(w http.ResponseWriter, r *http.Request) {
	convID := r.PathValue("id")
	s.serveSSE(w, r, realtime.ConvTopic(convID))
}

func (s *Server) HandlerGlobalEventsStream(w http.ResponseWriter, r *http.Request) {
	s.serveSSE(w, r, "global")
}

func (s *Server) serveSSE(w http.ResponseWriter, r *http.Request, topic realtime.Topic) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no") // Important for Cloud Run / reverse proxies.

	ch, cancel := s.Broker.Subscribe(topic)
	defer cancel()

	// Send immediate connected heartbeat.
	fmt.Fprintf(w, "event: connected\ndata: {\"topic\":%q}\n\n", topic) // #nosec G705 -- text/event-stream, topic is quoted
	flusher.Flush()

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.shutdownCh:
			return
		case <-heartbeat.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case data, open := <-ch:
			if !open {
				return
			}
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		}
	}
}

// CloseStreams signals all active SSE handlers to exit immediately during shutdown.
func (s *Server) CloseStreams() {
	s.shutdownOnce.Do(func() {
		close(s.shutdownCh)
	})
}
