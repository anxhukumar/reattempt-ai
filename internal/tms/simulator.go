package tms

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// This section provides an in-memory TMS simulator for offline evaluations and local demos.

type SimulatedWrite struct {
	AWB            string
	Action         string
	IdempotencyKey string
	Payload        json.RawMessage
}

type SimulatorTMSClient struct {
	mu                sync.RWMutex
	ndrs              map[string]NDREvent
	unserviceablePins map[string]bool
	writes            []SimulatedWrite
	idempotencySeen   map[string]json.RawMessage
	nextSeq           int
}

func NewSimulatorTMSClient(unserviceablePincodes ...string) *SimulatorTMSClient {
	bad := make(map[string]bool, len(unserviceablePincodes))
	for _, p := range unserviceablePincodes {
		if p != "" {
			bad[p] = true
		}
	}
	return &SimulatorTMSClient{
		ndrs:              make(map[string]NDREvent),
		unserviceablePins: bad,
		idempotencySeen:   make(map[string]json.RawMessage),
	}
}

func (s *SimulatorTMSClient) SeedNDR(evt NDREvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ndrs[evt.AWB] = evt
}

func (s *SimulatorTMSClient) SetUnserviceablePincode(pincode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if pincode != "" {
		s.unserviceablePins[pincode] = true
	}
}

func (s *SimulatorTMSClient) Writes() []SimulatedWrite {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]SimulatedWrite, len(s.writes))
	copy(out, s.writes)
	return out
}

func (s *SimulatorTMSClient) ListOpenNDRs(_ context.Context, _ string, page, perPage int) (*NDRListPage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if page > 1 {
		return &NDRListPage{}, nil
	}
	items := make([]NDREvent, 0, len(s.ndrs))
	for _, e := range s.ndrs {
		items = append(items, e)
		if perPage > 0 && len(items) >= perPage {
			break
		}
	}
	return &NDRListPage{Items: items}, nil
}

func (s *SimulatorTMSClient) GetNDRByAWB(_ context.Context, _, awb string) (*NDREvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	evt, ok := s.ndrs[awb]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, awb)
	}
	return &evt, nil
}

func (s *SimulatorTMSClient) GetShipmentRaw(_ context.Context, _, awb string) (json.RawMessage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, _ := json.Marshal(map[string]any{"awb": awb, "status": "ok", "writes": len(s.writes)})
	return b, nil
}

func (s *SimulatorTMSClient) CheckPincode(_ context.Context, _, pincode string) (*PincodeResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(pincode) != 6 {
		return &PincodeResult{Pincode: pincode, Serviceable: false, Reason: "invalid format"}, nil
	}
	if s.unserviceablePins[pincode] {
		return &PincodeResult{Pincode: pincode, Serviceable: false, Reason: "not serviceable"}, nil
	}
	return &PincodeResult{Pincode: pincode, Serviceable: true}, nil
}

func (s *SimulatorTMSClient) recordWrite(awb, action, idempotencyKey string, payload any) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if idempotencyKey != "" {
		if prev, ok := s.idempotencySeen[idempotencyKey]; ok {
			return prev, nil
		}
	}
	raw, _ := json.Marshal(payload)
	resp, _ := json.Marshal(map[string]any{"status": "ok", "awb": awb, "action": action})
	s.writes = append(s.writes, SimulatedWrite{
		AWB:            awb,
		Action:         action,
		IdempotencyKey: idempotencyKey,
		Payload:        raw,
	})
	if idempotencyKey != "" {
		s.idempotencySeen[idempotencyKey] = resp
	}
	return resp, nil
}

func (s *SimulatorTMSClient) ScheduleReattempt(_ context.Context, _, awb string, req ReattemptRequest, key string) (json.RawMessage, error) {
	return s.recordWrite(awb, "reattempt", key, req)
}

func (s *SimulatorTMSClient) UpdateAddress(_ context.Context, _, awb string, req UpdateAddressRequest, key string) (json.RawMessage, error) {
	return s.recordWrite(awb, "address_update", key, req)
}

func (s *SimulatorTMSClient) SwitchToPrepaid(_ context.Context, _, awb, key string) (json.RawMessage, error) {
	return s.recordWrite(awb, "prepaid", key, map[string]string{"mode": "prepaid"})
}

func (s *SimulatorTMSClient) MarkRTO(_ context.Context, _, awb, reason, key string) (json.RawMessage, error) {
	return s.recordWrite(awb, "rto", key, map[string]string{"reason": reason})
}

func (s *SimulatorTMSClient) OptOut(_ context.Context, _, awb, key string) (json.RawMessage, error) {
	return s.recordWrite(awb, "opt_out", key, map[string]any{})
}

func (s *SimulatorTMSClient) CreateSandboxNDR(_ context.Context, _ string, req SandboxNDRRequest) (*NDREvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextSeq++
	lang := req.Language
	var langPtr *string
	if lang != "" {
		langPtr = &lang
	}
	name := req.CustomerName
	if name == "" {
		name = "Aarav Verma"
	}
	reason := req.ReasonCode
	if reason == "" {
		reason = "CUSTOMER_NOT_REACHABLE"
	}
	evt := NDREvent{
		NDRID:         fmt.Sprintf("NDRSIM%05d", s.nextSeq),
		AWB:           fmt.Sprintf("DLVSIM%05d", s.nextSeq),
		Brand:         "Bewakoof",
		ReasonCode:    reason,
		CourierRemark: "Simulated NDR created from Ops Console",
		AttemptNo:     1,
		AttemptedAt:   time.Now().UTC(),
		PaymentMode:   "COD",
		CODAmount:     699,
		Customer:      Customer{Name: name, Phone: "9800000001", PreferredLanguage: langPtr},
		Address:       Address{Line1: "42 MG Road", City: "Bengaluru", Pincode: "560001"},
		Items:         []OrderItem{{SKU: "SIM-1", Name: "Cotton T-Shirt", Qty: 1}},
	}
	s.ndrs[evt.AWB] = evt
	return &evt, nil
}
