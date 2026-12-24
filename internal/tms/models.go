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

// NDRListPage is a paginated response.
type NDRListPage struct {
	Items    []NDREvent
	NextPage *int
}

// TransportClient is the provider-agnostic boundary.
type TransportClient interface {
	ListOpenNDRs(ctx context.Context, apiKey string, page, perPage int) (*NDRListPage, error)
	GetShipmentRaw(ctx context.Context, apiKey, awb string) (json.RawMessage, error)
}
