package agent

import (
	"context"
	"encoding/json"
	"time"

	"github.com/anxhukumar/reattempt-ai/internal/tms"
)

type Shipment struct {
	AWB               string
	LatestNDRID       string
	Brand             string
	ReasonCode        string
	CourierRemark     string
	AttemptNo         int32
	AttemptedAt       time.Time
	PaymentMode       string
	CODAmount         int32
	CustomerName      string
	CustomerPhone     string
	PreferredLanguage string
	AddressLine1      string
	AddressLandmark   string
	AddressCity       string
	AddressPincode    string
	Items             []tms.OrderItem
	NDRStatus         string // open | resolved | rto | opted_out | escalated
	ResolutionAction  string
	OptedOut          bool
	HumanTakeover     bool
	ReminderCount     int32
}

type Conversation struct {
	ID            string          `json:"id"`
	AWB           string          `json:"awb"`
	Language      string          `json:"language"`
	Status        string          `json:"status"`
	TMSAPIKeyEnc  []byte          `json:"-"`
	UnitTokensEnc []byte          `json:"-"`
	PendingAction json.RawMessage `json:"pending_action,omitempty"`
	LastOutcome   string          `json:"last_outcome,omitempty"`
	TotalCostINR  float64         `json:"total_cost_inr"`
	IsEval        bool            `json:"is_eval"`
	CreatedAt     time.Time       `json:"created_at"`
}

type Message struct {
	ID             int64     `json:"id"`
	ConversationID string    `json:"conversation_id"`
	AWB            string    `json:"awb"`
	Sender         string    `json:"sender"` // customer | agent | ops | system
	ContentMasked  string    `json:"content_masked"`
	ContentRaw     string    `json:"content_raw"`
	InputTokens    int32     `json:"input_tokens"`
	OutputTokens   int32     `json:"output_tokens"`
	CostINR        float64   `json:"cost_inr"`
	CreatedAt      time.Time `json:"created_at"`
}

type BrandPolicy struct {
	Brand              string `json:"brand"`
	AllowPrepaidSwitch bool   `json:"allow_prepaid_switch"`
	MaxReattemptDays   int    `json:"max_reattempt_days"`
	SupportContact     string `json:"support_contact"`
	CustomTone         string `json:"custom_tone"`
}

type TMSWriteRecord struct {
	IdempotencyKey string
	Status         string
	ResponseBody   json.RawMessage
}

// Repository abstracts Postgres (cmd/server) and in-memory storage (cmd/eval).
type Repository interface {
	GetShipment(ctx context.Context, awb string) (*Shipment, error)
	UpdateShipmentLifecycle(ctx context.Context, awb, status, action string, optedOut, humanTakeover bool) (*Shipment, error)
	UpdateShipmentAddress(ctx context.Context, awb, line1, landmark, city, pincode string) error
	UpdateShipmentPaymentMode(ctx context.Context, awb, mode string) error
	SetHumanTakeover(ctx context.Context, awb string, enabled bool) (*Shipment, error)
	IncrementReminder(ctx context.Context, awb string) (*Shipment, error)

	UpsertConversation(ctx context.Context, conv Conversation) (*Conversation, error)
	GetConversationByID(ctx context.Context, id string) (*Conversation, error)
	GetConversationByAWB(ctx context.Context, awb string) (*Conversation, error)
	UpdateConversationState(ctx context.Context, id, lang, status string, pending json.RawMessage, outcome string, addCostINR float64, unitTokensEnc []byte) (*Conversation, error)

	InsertMessage(ctx context.Context, msg Message) (*Message, error)
	ListMessages(ctx context.Context, convID string) ([]Message, error)
	InsertTimeline(ctx context.Context, awb, eventType, actor, summary string, metadata map[string]any) error

	GetTMSWrite(ctx context.Context, idempotencyKey string) (*TMSWriteRecord, error)
	RecordTMSWritePending(ctx context.Context, idempotencyKey, awb, action string, reqPayload json.RawMessage) error
	UpdateTMSWriteResult(ctx context.Context, idempotencyKey, status string, httpStatus int32, respBody json.RawMessage) error

	GetBrandPolicy(ctx context.Context, brand string) BrandPolicy
}
