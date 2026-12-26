package api

import (
	"log/slog"
	"net/http"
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
		Cfg:       cfg,
		Logger:    logger,
		Store:     st,
		Syncer:    syncer,
		TMSClient: tmsClient,
		Agent:     eng,
		Broker:    broker,
		LLMRouter: llmRouter,
	}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	readLim := newIPRateLimiter(120, time.Minute)
	chatLim := newIPRateLimiter(s.Cfg.ChatAPIRPM, time.Minute)
	evalLim := newIPRateLimiter(s.Cfg.EvalAPIRPM, time.Minute)
	adminLim := newIPRateLimiter(5, time.Minute)

	// Health & TMS Webhook
	mux.HandleFunc("GET /api/healthz", s.HandlerHealthz)
	mux.HandleFunc("POST /webhooks/tms", s.withRateLimit(readLim, s.HandlerTMSWebhook))

	// Competition Grader Synchronous Eval Hooks
	mux.HandleFunc("POST /api/eval/conversations", s.withRateLimit(evalLim, s.HandlerEvalStartConversation))
	mux.HandleFunc("POST /api/eval/conversations/{id}/messages", s.withRateLimit(evalLim, s.HandlerEvalCustomerMessage))

	// Dashboard & Split-Screen Ops Console
	mux.HandleFunc("GET /api/kpis", s.withRateLimit(readLim, s.HandlerKPIs))
	mux.HandleFunc("GET /api/shipments", s.withRateLimit(readLim, s.HandlerListShipments))
	mux.HandleFunc("GET /api/shipments/{awb}", s.withRateLimit(readLim, s.HandlerGetShipmentDetail))
	mux.HandleFunc("POST /api/shipments/{awb}/simulate", s.withRateLimit(chatLim, s.HandlerStartSimulation))
	mux.HandleFunc("POST /api/shipments/{awb}/takeover", s.withRateLimit(readLim, s.HandlerToggleTakeover))
	mux.HandleFunc("POST /api/shipments/{awb}/no-reply-timeout", s.withRateLimit(chatLim, s.HandlerSimulateNoReply))
	mux.HandleFunc("POST /api/shipments/{awb}/reset", s.withRateLimit(chatLim, s.HandlerResetSingleSimulation))
	mux.HandleFunc("POST /api/admin/reset-simulations", s.withRateLimit(adminLim, s.HandlerResetAllSimulations))
	mux.HandleFunc("POST /api/sandbox/ndr", s.withRateLimit(chatLim, s.HandlerCreateDemoNDR))

	// Chat Turns & Real-Time SSE Streams
	mux.HandleFunc("POST /api/conversations/{id}/messages", s.withRateLimit(chatLim, s.HandlerDashboardCustomerMessage))
	mux.HandleFunc("POST /api/conversations/{id}/ops-messages", s.withRateLimit(readLim, s.HandlerOpsMessage))
	mux.HandleFunc("GET /api/conversations/{id}/stream", s.HandlerConversationStream)
	mux.HandleFunc("GET /api/events/stream", s.HandlerGlobalEventsStream)

	// G2 Brand Config Tab
	mux.HandleFunc("GET /api/brands", s.withRateLimit(readLim, s.HandlerListBrands))
	mux.HandleFunc("PUT /api/brands/{brand}", s.withRateLimit(readLim, s.HandlerUpsertBrand))

	return s.withCORS(mux)
}
