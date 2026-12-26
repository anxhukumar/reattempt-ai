package agent

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/anxhukumar/reattempt-ai/internal/store"
	"github.com/anxhukumar/reattempt-ai/internal/store/db"
	"github.com/anxhukumar/reattempt-ai/internal/tms"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type PostgresRepo struct {
	store *store.Store
}

func NewPostgresRepo(st *store.Store) *PostgresRepo {
	return &PostgresRepo{store: st}
}

func mapShipment(row db.Shipment) *Shipment {
	var items []tms.OrderItem
	_ = json.Unmarshal(row.Items, &items)
	return &Shipment{
		AWB:               row.Awb,
		LatestNDRID:       row.LatestNdrID,
		Brand:             row.Brand,
		ReasonCode:        row.ReasonCode,
		CourierRemark:     row.CourierRemark,
		AttemptNo:         row.AttemptNo,
		AttemptedAt:       row.AttemptedAt.Time,
		PaymentMode:       row.PaymentMode,
		CODAmount:         row.CodAmount,
		CustomerName:      row.CustomerName,
		CustomerPhone:     row.CustomerPhone,
		PreferredLanguage: row.PreferredLanguage.String,
		AddressLine1:      row.AddressLine1,
		AddressLandmark:   row.AddressLandmark,
		AddressCity:       row.AddressCity,
		AddressPincode:    row.AddressPincode,
		Items:             items,
		NDRStatus:         row.NdrStatus,
		ResolutionAction:  row.ResolutionAction.String,
		OptedOut:          row.OptedOut,
		HumanTakeover:     row.HumanTakeover,
		ReminderCount:     row.ReminderCount,
	}
}

func mapConversation(row db.Conversation) *Conversation {
	return &Conversation{
		ID:            row.ID,
		AWB:           row.Awb,
		Language:      row.Language,
		Status:        row.Status,
		TMSAPIKeyEnc:  row.TmsApiKeyEnc,
		UnitTokensEnc: row.UnitTokensEnc,
		PendingAction: row.PendingAction,
		LastOutcome:   row.LastOutcome.String,
		TotalCostINR:  row.TotalCostInr,
		IsEval:        row.IsEval,
		CreatedAt:     row.CreatedAt.Time,
	}
}

func mapMessage(row db.Message) Message {
	return Message{
		ID:             row.ID,
		ConversationID: row.ConversationID,
		AWB:            row.Awb,
		Sender:         row.Sender,
		ContentMasked:  row.ContentMasked,
		ContentRaw:     row.ContentRaw,
		InputTokens:    row.InputTokens,
		OutputTokens:   row.OutputTokens,
		CostINR:        row.CostInr,
		CreatedAt:      row.CreatedAt.Time,
	}
}

func (r *PostgresRepo) GetShipment(ctx context.Context, awb string) (*Shipment, error) {
	row, err := r.store.Queries.GetShipmentByAWB(ctx, awb)
	if err != nil {
		return nil, err
	}
	return mapShipment(row), nil
}

func (r *PostgresRepo) UpdateShipmentLifecycle(ctx context.Context, awb, status, action string, optedOut, humanTakeover bool) (*Shipment, error) {
	var act pgtype.Text
	if action != "" {
		act = pgtype.Text{String: action, Valid: true}
	}
	row, err := r.store.Queries.UpdateShipmentLifecycle(ctx, db.UpdateShipmentLifecycleParams{
		Awb:              awb,
		NdrStatus:        status,
		ResolutionAction: act,
		Column4:          optedOut,
		Column5:          humanTakeover,
	})
	if err != nil {
		return nil, err
	}
	return mapShipment(row), nil
}

func (r *PostgresRepo) UpdateShipmentAddress(ctx context.Context, awb, line1, landmark, city, pincode string) error {
	_, err := r.store.Queries.UpdateShipmentAddress(ctx, db.UpdateShipmentAddressParams{
		Awb:             awb,
		AddressLine1:    line1,
		AddressLandmark: landmark,
		AddressCity:     city,
		AddressPincode:  pincode,
	})
	return err
}

func (r *PostgresRepo) UpdateShipmentPaymentMode(ctx context.Context, awb, mode string) error {
	_, err := r.store.Queries.UpdateShipmentPaymentMode(ctx, db.UpdateShipmentPaymentModeParams{
		Awb:         awb,
		PaymentMode: mode,
	})
	return err
}

func (r *PostgresRepo) SetHumanTakeover(ctx context.Context, awb string, enabled bool) (*Shipment, error) {
	row, err := r.store.Queries.SetShipmentHumanTakeover(ctx, db.SetShipmentHumanTakeoverParams{
		Awb:           awb,
		HumanTakeover: enabled,
	})
	if err != nil {
		return nil, err
	}
	return mapShipment(row), nil
}

func (r *PostgresRepo) IncrementReminder(ctx context.Context, awb string) (*Shipment, error) {
	row, err := r.store.Queries.IncrementShipmentReminder(ctx, awb)
	if err != nil {
		return nil, err
	}
	return mapShipment(row), nil
}

func (r *PostgresRepo) UpsertConversation(ctx context.Context, conv Conversation) (*Conversation, error) {
	row, err := r.store.Queries.UpsertConversation(ctx, db.UpsertConversationParams{
		ID:           conv.ID,
		Awb:          conv.AWB,
		Language:     conv.Language,
		TmsApiKeyEnc: conv.TMSAPIKeyEnc,
		IsEval:       conv.IsEval,
	})
	if err != nil {
		return nil, err
	}
	return mapConversation(row), nil
}

func (r *PostgresRepo) GetConversationByID(ctx context.Context, id string) (*Conversation, error) {
	row, err := r.store.Queries.GetConversationByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return mapConversation(row), nil
}

func (r *PostgresRepo) GetConversationByAWB(ctx context.Context, awb string) (*Conversation, error) {
	row, err := r.store.Queries.GetConversationByAWB(ctx, awb)
	if err != nil {
		return nil, err
	}
	return mapConversation(row), nil
}

func (r *PostgresRepo) UpdateConversationState(ctx context.Context, id, lang, status string, pending json.RawMessage, outcome string, addCostINR float64, unitTokensEnc []byte) (*Conversation, error) {
	var out pgtype.Text
	if outcome != "" {
		out = pgtype.Text{String: outcome, Valid: true}
	}
	row, err := r.store.Queries.UpdateConversationState(ctx, db.UpdateConversationStateParams{
		ID:            id,
		Language:      lang,
		Status:        status,
		PendingAction: pending,
		LastOutcome:   out,
		TotalCostInr:  addCostINR,
		UnitTokensEnc: unitTokensEnc,
	})
	if err != nil {
		return nil, err
	}
	return mapConversation(row), nil
}

func (r *PostgresRepo) InsertMessage(ctx context.Context, msg Message) (*Message, error) {
	row, err := r.store.Queries.InsertMessage(ctx, db.InsertMessageParams{
		ConversationID: msg.ConversationID,
		Awb:            msg.AWB,
		Sender:         msg.Sender,
		ContentMasked:  msg.ContentMasked,
		ContentRaw:     msg.ContentRaw,
		InputTokens:    msg.InputTokens,
		OutputTokens:   msg.OutputTokens,
		CostInr:        msg.CostINR,
	})
	if err != nil {
		return nil, err
	}
	out := mapMessage(row)
	return &out, nil
}

func (r *PostgresRepo) ListMessages(ctx context.Context, convID string) ([]Message, error) {
	rows, err := r.store.Queries.ListMessagesByConversation(ctx, convID)
	if err != nil {
		return nil, err
	}
	out := make([]Message, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapMessage(row))
	}
	return out, nil
}

func (r *PostgresRepo) InsertTimeline(ctx context.Context, awb, eventType, actor, summary string, metadata map[string]any) error {
	raw, _ := json.Marshal(metadata)
	if len(raw) == 0 || string(raw) == "null" {
		raw = []byte(`{}`)
	}
	return r.store.Queries.InsertTimelineEvent(ctx, db.InsertTimelineEventParams{
		Awb:       awb,
		EventType: eventType,
		Actor:     actor,
		Summary:   summary,
		Metadata:  raw,
	})
}

func (r *PostgresRepo) GetTMSWrite(ctx context.Context, idempotencyKey string) (*TMSWriteRecord, error) {
	row, err := r.store.Queries.GetTMSWriteByKey(ctx, idempotencyKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &TMSWriteRecord{
		IdempotencyKey: row.IdempotencyKey,
		Status:         row.Status,
		ResponseBody:   row.ResponseBody,
	}, nil
}

func (r *PostgresRepo) RecordTMSWritePending(ctx context.Context, idempotencyKey, awb, action string, reqPayload json.RawMessage) error {
	return r.store.Queries.InsertTMSWritePending(ctx, db.InsertTMSWritePendingParams{
		IdempotencyKey: idempotencyKey,
		Awb:            awb,
		Action:         action,
		RequestPayload: reqPayload,
	})
}

func (r *PostgresRepo) UpdateTMSWriteResult(ctx context.Context, idempotencyKey, status string, httpStatus int32, respBody json.RawMessage) error {
	return r.store.Queries.UpdateTMSWriteResult(ctx, db.UpdateTMSWriteResultParams{
		IdempotencyKey: idempotencyKey,
		Status:         status,
		HttpStatus:     pgtype.Int4{Int32: httpStatus, Valid: true},
		ResponseBody:   respBody,
	})
}

func (r *PostgresRepo) GetBrandPolicy(ctx context.Context, brand string) BrandPolicy {
	row, err := r.store.Queries.GetBrandConfig(ctx, brand)
	if err != nil {
		return BrandPolicy{
			Brand:              brand,
			AllowPrepaidSwitch: true,
			MaxReattemptDays:   3,
			SupportContact:     "Gurugram NDR Desk",
			CustomTone:         "polite, concise, helpful",
		}
	}
	return BrandPolicy{
		Brand:              row.Brand,
		AllowPrepaidSwitch: row.AllowPrepaidSwitch,
		MaxReattemptDays:   int(row.MaxReattemptDays),
		SupportContact:     row.SupportContact,
		CustomTone:         row.CustomTone,
	}
}
