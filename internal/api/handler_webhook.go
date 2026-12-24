package api

import (
	"encoding/json"
	"net/http"

	"github.com/anxhukumar/reattempt-ai/internal/tms"
)

type webhookEnvelope struct {
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data"`
}

// HandlerTMSWebhook receives ndr.created callbacks from the Dellivery TMS.
func (s *Server) HandlerTMSWebhook(w http.ResponseWriter, r *http.Request) {
	logger := s.Logger.With("handler", "handler_tms_webhook")

	var raw json.RawMessage
	if err := DecodeJson(w, r, &raw); err != nil {
		msgToDev := "tms webhook posted invalid json data"
		msgToClient := "invalid JSON payload"
		RespondWithWarn(w, logger, msgToDev, msgToClient, err, http.StatusBadRequest)
		return
	}

	var env webhookEnvelope
	_ = json.Unmarshal(raw, &env)

	// Ignore unrelated webhook event types gracefully with 200 OK.
	if env.Event != "" && env.Event != "ndr.created" {
		logger.Info("ignoring non-ndr webhook event", "event", env.Event)
		_ = RespondWithJSON(w, http.StatusOK, map[string]string{"status": "ignored"})
		return
	}

	eventBytes := raw
	if len(env.Data) > 0 {
		eventBytes = env.Data
	}

	var ndrEvt tms.NDREvent
	if err := json.Unmarshal(eventBytes, &ndrEvt); err != nil {
		msgToDev := "failed to decode ndr event from webhook payload"
		msgToClient := "invalid NDR event payload"
		RespondWithWarn(w, logger, msgToDev, msgToClient, err, http.StatusBadRequest)
		return
	}

	if ndrEvt.NDRID == "" || ndrEvt.AWB == "" {
		msgToDev := "webhook missing required ndr_id or awb"
		msgToClient := "ndr_id and awb are required"
		RespondWithWarn(w, logger, msgToDev, msgToClient, nil, http.StatusBadRequest)
		return
	}

	// Attach non-PII identifiers to logger context.
	logger = logger.With("ndr_id", ndrEvt.NDRID, "awb", ndrEvt.AWB, "reason_code", ndrEvt.ReasonCode)

	isNew, err := s.Syncer.IngestNDR(r.Context(), ndrEvt, "webhook")
	if err != nil {
		msgToDev := "error saving incoming webhook ndr to database"
		RespondWithError(w, logger, msgToDev, err, http.StatusInternalServerError)
		return
	}

	status := "duplicate_ignored"
	if isNew {
		status = "ingested"
		logger.Info("new ndr ingested from webhook")
	} else {
		logger.Info("duplicate ndr webhook ignored")
	}

	if err := RespondWithJSON(w, http.StatusOK, map[string]any{
		"status": status,
		"ndr_id": ndrEvt.NDRID,
		"awb":    ndrEvt.AWB,
	}); err != nil {
		logger.Error("failed to send webhook response", "err", err)
	}
}
