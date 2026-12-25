package tms

import (
	"context"
	"encoding/json"
	"time"
)

type NDREvent struct {
	NDRID         string      `json:"ndr_id"`
	AWB           string      `json:"awb"`
	Brand         string      `json:"brand"`
	ReasonCode    string      `json:"reason_code"`
	CourierRemark string      `json:"courier_remark"`
	AttemptNo     int32       `json:"attempt_no"`
	AttemptedAt   time.Time   `json:"attempted_at"`
	PaymentMode   string      `json:"payment_mode"`
	CODAmount     int32       `json:"cod_amount"`
	Customer      Customer    `json:"customer"`
	Address       Address     `json:"address"`
	Items         []OrderItem `json:"items"`
}

type Customer struct {
	Name              string  `json:"name"`
	Phone             string  `json:"phone"`
	PreferredLanguage *string `json:"preferred_language"`
}

type Address struct {
	Line1   string `json:"line1"`
	City    string `json:"city"`
	Pincode string `json:"pincode"`
}

type OrderItem struct {
	SKU  string `json:"sku"`
	Name string `json:"name"`
	Qty  int    `json:"qty"`
}

type NDRListPage struct {
	Items    []NDREvent
	NextPage *int
}

type ReattemptRequest struct {
	Date string `json:"date"` // YYYY-MM-DD (IST)
	Slot string `json:"slot"` // morning | afternoon | evening
	Note string `json:"note"`
}

type UpdateAddressRequest struct {
	Line1    string `json:"line1"`
	Landmark string `json:"landmark"`
	City     string `json:"city"`
	Pincode  string `json:"pincode"`
}

type PincodeResult struct {
	Pincode     string `json:"pincode"`
	Serviceable bool   `json:"serviceable"`
	City        string `json:"city,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

type SandboxNDRRequest struct {
	ReasonCode   string `json:"reason_code"`
	Language     string `json:"language,omitempty"`
	CustomerName string `json:"customer_name,omitempty"`
}

// TransportClient is the provider-agnostic boundary implemented by DelliveryClient and SimulatorTMSClient.
type TransportClient interface {
	ListOpenNDRs(ctx context.Context, apiKey string, page, perPage int) (*NDRListPage, error)
	GetNDRByAWB(ctx context.Context, apiKey, awb string) (*NDREvent, error)
	GetShipmentRaw(ctx context.Context, apiKey, awb string) (json.RawMessage, error)
	CheckPincode(ctx context.Context, apiKey, pincode string) (*PincodeResult, error)
	ScheduleReattempt(ctx context.Context, apiKey, awb string, req ReattemptRequest, idempotencyKey string) (json.RawMessage, error)
	UpdateAddress(ctx context.Context, apiKey, awb string, req UpdateAddressRequest, idempotencyKey string) (json.RawMessage, error)
	SwitchToPrepaid(ctx context.Context, apiKey, awb, idempotencyKey string) (json.RawMessage, error)
	MarkRTO(ctx context.Context, apiKey, awb, reason, idempotencyKey string) (json.RawMessage, error)
	OptOut(ctx context.Context, apiKey, awb, idempotencyKey string) (json.RawMessage, error)
	CreateSandboxNDR(ctx context.Context, apiKey string, req SandboxNDRRequest) (*NDREvent, error)
}
