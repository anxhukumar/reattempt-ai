package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/anxhukumar/reattempt-ai/internal/agent"
	"github.com/anxhukumar/reattempt-ai/internal/llm"
	"github.com/anxhukumar/reattempt-ai/internal/store/db"
	"github.com/anxhukumar/reattempt-ai/internal/tms"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// GET /api/kpis
// HandlerKPIs aggregates NDR outcome counts, rescue rate, cost-per-rescue, and today's LLM call count for the dashboard cards.
func (s *Server) HandlerKPIs(w http.ResponseWriter, r *http.Request) {
	stats, err := s.Store.Queries.GetKPIStats(r.Context())
	if err != nil {
		RespondWithError(w, s.Logger, "failed fetching kpis", err, http.StatusInternalServerError)
		return
	}
	totalResolvedBase := stats.ResolvedCount + stats.RtoCount + stats.EscalatedCount + stats.OptedOutCount
	var rescueRate, costPerRescue float64
	if totalResolvedBase > 0 {
		rescueRate = (float64(stats.ResolvedCount) / float64(totalResolvedBase)) * 100.0
	}
	if stats.ResolvedCount > 0 {
		costPerRescue = stats.TotalCostInr / float64(stats.ResolvedCount)
	}

	_ = RespondWithJSON(w, http.StatusOK, map[string]any{
		"open":                stats.OpenCount,
		"resolved":            stats.ResolvedCount,
		"rto":                 stats.RtoCount,
		"escalated":           stats.EscalatedCount,
		"opted_out":           stats.OptedOutCount,
		"rescue_rate_pct":     rescueRate,
		"total_cost_inr":      stats.TotalCostInr,
		"cost_per_rescue_inr": costPerRescue,
		"llm_calls_today":     s.LLMRouter.CallsToday(),
	})
}

// GET /api/shipments
// HandlerListShipments returns a paginated, filtered list of NDR shipments for the ops queue.
func (s *Server) HandlerListShipments(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.ParseInt(q.Get("limit"), 10, 32)
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	offset, _ := strconv.ParseInt(q.Get("offset"), 10, 32)
	if offset < 0 {
		offset = 0
	}

	optText := func(v string) pgtype.Text {
		if v == "" {
			return pgtype.Text{}
		}
		return pgtype.Text{String: v, Valid: true}
	}

	rows, err := s.Store.Queries.ListShipmentsFiltered(r.Context(), db.ListShipmentsFilteredParams{
		NdrStatus:  optText(q.Get("status")),
		ReasonCode: optText(q.Get("reason_code")),
		Brand:      optText(q.Get("brand")),
		Search:     optText(q.Get("search")),
		Limit:      int32(limit),
		Offset:     int32(offset),
	})
	if err != nil {
		RespondWithError(w, s.Logger, "failed listing shipments", err, http.StatusInternalServerError)
		return
	}
	_ = RespondWithJSON(w, http.StatusOK, map[string]any{"shipments": rows})
}

// GET /api/shipments/{awb}
// HandlerGetShipmentDetail fetches a single shipment along with its timeline, scrubbed conversation (no encrypted keys/tokens), and chat messages.
func (s *Server) HandlerGetShipmentDetail(w http.ResponseWriter, r *http.Request) {
	awb := r.PathValue("awb")
	shipment, err := s.Store.Queries.GetShipmentByAWB(r.Context(), awb)
	if errors.Is(err, pgx.ErrNoRows) {
		RespondWithWarn(w, s.Logger, "shipment not found", "shipment not found", err, http.StatusNotFound)
		return
	}
	if err != nil {
		RespondWithError(w, s.Logger, "failed getting shipment", err, http.StatusInternalServerError)
		return
	}

	timeline, _ := s.Store.Queries.ListTimelineByAWB(r.Context(), awb)

	var convResp any
	var msgs []db.Message
	if conv, err := s.Store.Queries.GetConversationByAWB(r.Context(), awb); err == nil {
		// Never expose encrypted TMS key or PII unit-token maps to the frontend.
		conv.TmsApiKeyEnc = nil
		conv.UnitTokensEnc = nil
		convResp = conv
		msgs, _ = s.Store.Queries.ListMessagesByConversation(r.Context(), conv.ID)
	}

	_ = RespondWithJSON(w, http.StatusOK, map[string]any{
		"shipment":     shipment,
		"conversation": convResp,
		"messages":     msgs,
		"timeline":     timeline,
	})
}

// POST /api/shipments/{awb}/simulate
// HandlerStartSimulation starts AI outreach on demand for a shipment so it can be simulated in the dashboard.
func (s *Server) HandlerStartSimulation(w http.ResponseWriter, r *http.Request) {
	awb := r.PathValue("awb")
	conv, msgs, err := s.Agent.StartConversation(r.Context(), awb, "", false)
	if err != nil {
		RespondWithError(w, s.Logger, "failed starting simulation", err, http.StatusInternalServerError)
		return
	}
	_ = RespondWithJSON(w, http.StatusOK, map[string]any{
		"conversation": conv,
		"messages":     msgs,
	})
}

// POST /api/conversations/{id}/messages
// HandlerDashboardCustomerMessage submits a customer-POV chat turn to the agent engine and returns updated conversation state, messages, and any executed action.
func (s *Server) HandlerDashboardCustomerMessage(w http.ResponseWriter, r *http.Request) {
	convID := r.PathValue("id")
	var req struct {
		Text string `json:"text"`
	}
	if err := DecodeJson(w, r, &req); err != nil {
		RespondWithWarn(w, s.Logger, "invalid chat message", "invalid JSON", err, http.StatusBadRequest)
		return
	}
	req.Text = strings.TrimSpace(req.Text)
	if req.Text == "" || len([]rune(req.Text)) > agent.MaxCustomerInputChars {
		RespondWithWarn(
			w, s.Logger,
			"invalid chat message length",
			"message must be between 1 and "+strconv.Itoa(agent.MaxCustomerInputChars)+" characters",
			nil, http.StatusBadRequest,
		)
		return
	}

	res, err := s.Agent.HandleCustomerMessage(r.Context(), convID, req.Text)
	if err != nil {
		if errors.Is(err, llm.ErrDailyBudgetExceeded) {
			RespondWithWarn(w, s.Logger, "daily llm budget hit", "Daily demo AI quota reached; try again tomorrow", err, http.StatusTooManyRequests)
			return
		}
		RespondWithError(w, s.Logger, "failed handling customer message", err, http.StatusInternalServerError)
		return
	}
	_ = RespondWithJSON(w, http.StatusOK, map[string]any{
		"conversation":    res.Conversation,
		"messages":        res.Messages,
		"executed_action": res.ExecutedAction,
	})
}

// POST /api/conversations/{id}/ops-messages
// HandlerOpsMessage posts a human operations reply into an active conversation from the dashboard.
func (s *Server) HandlerOpsMessage(w http.ResponseWriter, r *http.Request) {
	convID := r.PathValue("id")
	var req struct {
		Text string `json:"text"`
	}
	if err := DecodeJson(w, r, &req); err != nil {
		RespondWithWarn(w, s.Logger, "invalid ops message", "invalid JSON", err, http.StatusBadRequest)
		return
	}
	req.Text = strings.TrimSpace(req.Text)
	if req.Text == "" {
		RespondWithWarn(w, s.Logger, "invalid ops message", "text is required", nil, http.StatusBadRequest)
		return
	}
	msg, err := s.Agent.HandleOpsMessage(r.Context(), convID, req.Text)
	if err != nil {
		RespondWithWarn(w, s.Logger, "failed sending ops reply", err.Error(), err, http.StatusBadRequest)
		return
	}
	_ = RespondWithJSON(w, http.StatusOK, map[string]any{"message": msg})
}

// POST /api/shipments/{awb}/takeover
// HandlerToggleTakeover switches human takeover on or off for a shipment so ops can pause or resume AI replies.
func (s *Server) HandlerToggleTakeover(w http.ResponseWriter, r *http.Request) {
	awb := r.PathValue("awb")
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := DecodeJson(w, r, &req); err != nil {
		RespondWithWarn(w, s.Logger, "invalid takeover body", "invalid JSON", err, http.StatusBadRequest)
		return
	}
	sh, err := s.Agent.ToggleHumanTakeover(r.Context(), awb, req.Enabled)
	if err != nil {
		RespondWithError(w, s.Logger, "failed toggling takeover", err, http.StatusInternalServerError)
		return
	}
	_ = RespondWithJSON(w, http.StatusOK, map[string]any{"awb": sh.AWB, "human_takeover": sh.HumanTakeover})
}

// POST /api/shipments/{awb}/no-reply-timeout
// HandlerSimulateNoReply triggers the no-reply check (max-1 reminder or ops escalation) for demo testing.
func (s *Server) HandlerSimulateNoReply(w http.ResponseWriter, r *http.Request) {
	awb := r.PathValue("awb")
	conv, err := s.Store.Queries.GetConversationByAWB(r.Context(), awb)
	if err != nil {
		RespondWithWarn(w, s.Logger, "conversation not started", "start simulation first", err, http.StatusBadRequest)
		return
	}
	outcome, msg, err := s.Agent.TriggerNoReplyCheck(r.Context(), conv.ID)
	if err != nil {
		RespondWithError(w, s.Logger, "failed no-reply check", err, http.StatusInternalServerError)
		return
	}
	_ = RespondWithJSON(w, http.StatusOK, map[string]any{"outcome": outcome, "message": msg})
}

// POST /api/shipments/{awb}/reset
// HandlerResetSingleSimulation clears one shipment's conversation, TMS ledger entries, and non-ingest timeline events while resetting its status.
func (s *Server) HandlerResetSingleSimulation(w http.ResponseWriter, r *http.Request) {
	awb := r.PathValue("awb")
	err := s.Store.WithTx(r.Context(), func(q *db.Queries) error {
		if err := q.DeleteConversationByAWB(r.Context(), awb); err != nil {
			return err
		}
		if err := q.DeleteTMSLedgerByAWB(r.Context(), awb); err != nil {
			return err
		}
		if err := q.DeleteNonIngestTimelineByAWB(r.Context(), awb); err != nil {
			return err
		}
		return q.ResetShipmentStateByAWB(r.Context(), awb)
	})
	if err != nil {
		RespondWithError(w, s.Logger, "failed resetting shipment simulation", err, http.StatusInternalServerError)
		return
	}
	_ = RespondWithJSON(w, http.StatusOK, map[string]string{"status": "reset", "awb": awb})
}

// POST /api/admin/reset-simulations
// HandlerResetAllSimulations wipes all simulated conversations, ledgers, and lifecycle states (protected by X-Admin-Token) while preserving ingested NDRs.
func (s *Server) HandlerResetAllSimulations(w http.ResponseWriter, r *http.Request) {
	if s.Cfg.AdminToken != "" && r.Header.Get("X-Admin-Token") != s.Cfg.AdminToken {
		RespondWithWarn(w, s.Logger, "unauthorized admin reset attempt", "unauthorized", nil, http.StatusUnauthorized)
		return
	}
	err := s.Store.WithTx(r.Context(), func(q *db.Queries) error {
		if err := q.DeleteAllConversations(r.Context()); err != nil {
			return err
		}
		if err := q.DeleteAllTMSLedger(r.Context()); err != nil {
			return err
		}
		if err := q.DeleteAllNonIngestTimeline(r.Context()); err != nil {
			return err
		}
		return q.ResetAllShipmentStates(r.Context())
	})
	if err != nil {
		RespondWithError(w, s.Logger, "failed resetting all simulations", err, http.StatusInternalServerError)
		return
	}
	_ = RespondWithJSON(w, http.StatusOK, map[string]string{"status": "all_simulations_reset"})
}

// POST /api/sandbox/ndr
// HandlerCreateDemoNDR mints a fresh NDR in the TMS sandbox and immediately ingests it into Postgres for live demos.
func (s *Server) HandlerCreateDemoNDR(w http.ResponseWriter, r *http.Request) {
	var req tms.SandboxNDRRequest
	if err := DecodeJson(w, r, &req); err != nil {
		RespondWithWarn(w, s.Logger, "invalid demo ndr payload", "invalid JSON", err, http.StatusBadRequest)
		return
	}
	evt, err := s.TMSClient.CreateSandboxNDR(r.Context(), "", req)
	if err != nil {
		RespondWithError(w, s.Logger, "failed creating sandbox ndr", err, http.StatusBadGateway)
		return
	}
	_, err = s.Syncer.IngestNDR(r.Context(), *evt, "demo_trigger")
	if err != nil {
		RespondWithError(w, s.Logger, "failed ingesting created sandbox ndr", err, http.StatusInternalServerError)
		return
	}
	_ = RespondWithJSON(w, http.StatusCreated, evt)
}

// GET /api/brands
// HandlerListBrands returns all per-brand agent configuration overrides.
func (s *Server) HandlerListBrands(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.Queries.ListBrandConfigs(r.Context())
	if err != nil {
		RespondWithError(w, s.Logger, "failed listing brand configs", err, http.StatusInternalServerError)
		return
	}
	_ = RespondWithJSON(w, http.StatusOK, map[string]any{"brands": rows})
}

// PUT /api/brands/{brand}
// HandlerUpsertBrand creates or updates per-brand rules (prepaid switching, max reattempt days, support contact, and custom tone).
func (s *Server) HandlerUpsertBrand(w http.ResponseWriter, r *http.Request) {
	brand := r.PathValue("brand")
	var req struct {
		AllowPrepaidSwitch bool   `json:"allow_prepaid_switch"`
		MaxReattemptDays   int32  `json:"max_reattempt_days"`
		SupportContact     string `json:"support_contact"`
		CustomTone         string `json:"custom_tone"`
	}
	if err := DecodeJson(w, r, &req); err != nil {
		RespondWithWarn(w, s.Logger, "invalid brand config", "invalid JSON", err, http.StatusBadRequest)
		return
	}
	if req.MaxReattemptDays <= 0 {
		req.MaxReattemptDays = 3
	}
	row, err := s.Store.Queries.UpsertBrandConfig(r.Context(), db.UpsertBrandConfigParams{
		Brand:              brand,
		AllowPrepaidSwitch: req.AllowPrepaidSwitch,
		MaxReattemptDays:   req.MaxReattemptDays,
		SupportContact:     req.SupportContact,
		CustomTone:         req.CustomTone,
	})
	if err != nil {
		RespondWithError(w, s.Logger, "failed saving brand config", err, http.StatusInternalServerError)
		return
	}
	_ = RespondWithJSON(w, http.StatusOK, row)
}
