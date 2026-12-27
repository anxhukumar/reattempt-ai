package api

import (
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/anxhukumar/reattempt-ai/internal/agent"
	"github.com/anxhukumar/reattempt-ai/internal/config"
	"github.com/anxhukumar/reattempt-ai/internal/llm"
	"github.com/anxhukumar/reattempt-ai/internal/realtime"
	"github.com/anxhukumar/reattempt-ai/internal/store"
	"github.com/anxhukumar/reattempt-ai/internal/tms"
)

type Server struct {
	Cfg       *config.Config
	Logger    *slog.Logger
	Store     *store.Store
	Syncer    *tms.Syncer
	TMSClient tms.TransportClient
	Agent     *agent.Engine
	Broker    *realtime.Broker
	LLMRouter *llm.Router

	// For SSE Connection to drop gracefully
	shutdownCh   chan struct{}
	shutdownOnce sync.Once

	readLim  *ipRateLimiter
	chatLim  *ipRateLimiter
	evalLim  *ipRateLimiter
	adminLim *ipRateLimiter
}

func NewServer(
	cfg *config.Config,
	logger *slog.Logger,
	st *store.Store,
	syncer *tms.Syncer,
	tmsClient tms.TransportClient,
	eng *agent.Engine,
	broker *realtime.Broker,
	llmRouter *llm.Router,
) *Server {
	return &Server{
		Cfg:        cfg,
		Logger:     logger,
		Store:      st,
		Syncer:     syncer,
		TMSClient:  tmsClient,
		Agent:      eng,
		Broker:     broker,
		LLMRouter:  llmRouter,
		shutdownCh: make(chan struct{}),
		readLim:    newIPRateLimiter(120, time.Minute),
		chatLim:    newIPRateLimiter(cfg.ChatAPIRPM, time.Minute),
		evalLim:    newIPRateLimiter(cfg.EvalAPIRPM, time.Minute),
		adminLim:   newIPRateLimiter(5, time.Minute),
	}
}

// Close stops all background rate-limiter cleanup goroutines.
func (s *Server) Close() {
	s.CloseStreams()
	s.readLim.Stop()
	s.chatLim.Stop()
	s.evalLim.Stop()
	s.adminLim.Stop()
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	// Health & TMS Webhook
	mux.HandleFunc("GET /api/healthz", s.HandlerHealthz)
	mux.HandleFunc("POST /webhooks/tms", s.withRateLimit(s.readLim, s.HandlerTMSWebhook))

	// Competition Grader Synchronous Eval Hooks
	mux.HandleFunc("POST /api/eval/conversations", s.withRateLimit(s.evalLim, s.HandlerEvalStartConversation))
	mux.HandleFunc("POST /api/eval/conversations/{id}/messages", s.withRateLimit(s.evalLim, s.HandlerEvalCustomerMessage))

	// Dashboard & Split-Screen Ops Console
	mux.HandleFunc("GET /api/kpis", s.withRateLimit(s.readLim, s.HandlerKPIs))
	mux.HandleFunc("GET /api/shipments", s.withRateLimit(s.readLim, s.HandlerListShipments))
	mux.HandleFunc("GET /api/shipments/{awb}", s.withRateLimit(s.readLim, s.HandlerGetShipmentDetail))
	mux.HandleFunc("POST /api/shipments/{awb}/simulate", s.withRateLimit(s.chatLim, s.HandlerStartSimulation))
	mux.HandleFunc("POST /api/shipments/{awb}/takeover", s.withRateLimit(s.chatLim, s.HandlerToggleTakeover))
	mux.HandleFunc("POST /api/shipments/{awb}/no-reply-timeout", s.withRateLimit(s.chatLim, s.HandlerSimulateNoReply))
	mux.HandleFunc("POST /api/shipments/{awb}/reset", s.withRateLimit(s.chatLim, s.HandlerResetSingleSimulation))
	mux.HandleFunc("POST /api/admin/reset-simulations", s.withRateLimit(s.adminLim, s.HandlerResetAllSimulations))
	mux.HandleFunc("POST /api/sandbox/ndr", s.withRateLimit(s.chatLim, s.HandlerCreateDemoNDR))

	// Chat Turns & Real-Time SSE Streams
	mux.HandleFunc("POST /api/conversations/{id}/messages", s.withRateLimit(s.chatLim, s.HandlerDashboardCustomerMessage))
	mux.HandleFunc("POST /api/conversations/{id}/ops-messages", s.withRateLimit(s.readLim, s.HandlerOpsMessage))
	mux.HandleFunc("GET /api/conversations/{id}/stream", s.HandlerConversationStream)
	mux.HandleFunc("GET /api/events/stream", s.HandlerGlobalEventsStream)

	// Brand Config Tab
	mux.HandleFunc("GET /api/brands", s.withRateLimit(s.readLim, s.HandlerListBrands))
	mux.HandleFunc("PUT /api/brands/{brand}", s.withRateLimit(s.readLim, s.HandlerUpsertBrand))

	// Frontend static assets (WEB_DIR in local dev, embed.FS in production)
	mux.Handle("/", s.staticHandler())

	return s.withCORS(mux)
}
