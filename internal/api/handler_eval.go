package api

import (
	"errors"
	"net/http"

	"github.com/anxhukumar/reattempt-ai/internal/llm"
	"github.com/anxhukumar/reattempt-ai/internal/tms"
)

type evalTextMsg struct {
	Text string `json:"text"`
}

// POST /api/eval/conversations
func (s *Server) HandlerEvalStartConversation(w http.ResponseWriter, r *http.Request) {
	logger := s.Logger.With("handler", "eval_start_conversation")

	var req struct {
		AWB       string `json:"awb"`
		TMSAPIKey string `json:"tms_api_key"`
	}
	if err := DecodeJson(w, r, &req); err != nil {
		RespondWithWarn(w, logger, "invalid eval start json", "invalid JSON payload", err, http.StatusBadRequest)
		return
	}
	if req.AWB == "" || req.TMSAPIKey == "" {
		RespondWithWarn(w, logger, "missing awb or tms_api_key", "awb and tms_api_key are required", nil, http.StatusBadRequest)
		return
	}

	// Fetch NDR from TMS sandbox using the caller's tms_api_key and ingest into Postgres.
	evt, err := s.TMSClient.GetNDRByAWB(r.Context(), req.TMSAPIKey, req.AWB)
	if err != nil {
		if errors.Is(err, tms.ErrNotFound) {
			RespondWithWarn(w, logger, "eval awb not found in tms", "shipment NDR not found in TMS", err, http.StatusNotFound)
			return
		}
		RespondWithError(w, logger, "failed fetching eval ndr from tms", err, http.StatusBadGateway)
		return
	}
	if _, err := s.Syncer.IngestNDR(r.Context(), *evt, "eval"); err != nil {
		RespondWithError(w, logger, "failed ingesting eval ndr", err, http.StatusInternalServerError)
		return
	}

	conv, msgs, err := s.Agent.StartConversation(r.Context(), req.AWB, req.TMSAPIKey, true)
	if err != nil {
		RespondWithError(w, logger, "failed starting eval conversation", err, http.StatusInternalServerError)
		return
	}

	outMsgs := make([]evalTextMsg, 0, len(msgs))
	for _, m := range msgs {
		outMsgs = append(outMsgs, evalTextMsg{Text: m.ContentRaw})
	}

	_ = RespondWithJSON(w, http.StatusOK, map[string]any{
		"conversation_id": conv.ID,
		"messages":        outMsgs,
	})
}

// POST /api/eval/conversations/{id}/messages
func (s *Server) HandlerEvalCustomerMessage(w http.ResponseWriter, r *http.Request) {
	logger := s.Logger.With("handler", "eval_customer_message")
	convID := r.PathValue("id")

	var req struct {
		Text string `json:"text"`
	}
	if err := DecodeJson(w, r, &req); err != nil {
		RespondWithWarn(w, logger, "invalid eval message json", "invalid JSON payload", err, http.StatusBadRequest)
		return
	}
	if req.Text == "" {
		RespondWithWarn(w, logger, "empty eval message text", "text is required", nil, http.StatusBadRequest)
		return
	}

	res, err := s.Agent.HandleCustomerMessage(r.Context(), convID, req.Text)
	if err != nil {
		if errors.Is(err, llm.ErrDailyBudgetExceeded) {
			RespondWithWarn(w, logger, "daily llm call cap reached", "LLM daily budget exhausted", err, http.StatusTooManyRequests)
			return
		}
		RespondWithError(w, logger, "failed handling eval customer turn", err, http.StatusInternalServerError)
		return
	}

	outMsgs := make([]evalTextMsg, 0, len(res.Messages))
	for _, m := range res.Messages {
		outMsgs = append(outMsgs, evalTextMsg{Text: m.ContentRaw})
	}

	_ = RespondWithJSON(w, http.StatusOK, map[string]any{
		"messages": outMsgs,
	})
}
