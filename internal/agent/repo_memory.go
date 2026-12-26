package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

type MemoryRepo struct {
	mu         sync.Mutex
	shipments  map[string]*Shipment
	convsByID  map[string]*Conversation
	convsByAWB map[string]*Conversation
	messages   map[string][]Message
	writes     map[string]*TMSWriteRecord
	nextMsgID  int64
}

func NewMemoryRepo() *MemoryRepo {
	return &MemoryRepo{
		shipments:  make(map[string]*Shipment),
		convsByID:  make(map[string]*Conversation),
		convsByAWB: make(map[string]*Conversation),
		messages:   make(map[string][]Message),
		writes:     make(map[string]*TMSWriteRecord),
	}
}

func (m *MemoryRepo) SeedShipment(s *Shipment) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *s
	m.shipments[s.AWB] = &cp
}

func (m *MemoryRepo) GetShipment(_ context.Context, awb string) (*Shipment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.shipments[awb]
	if !ok {
		return nil, fmt.Errorf("shipment %s not found", awb)
	}
	cp := *s
	return &cp, nil
}

func (m *MemoryRepo) UpdateShipmentLifecycle(_ context.Context, awb, status, action string, optedOut, humanTakeover bool) (*Shipment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.shipments[awb]
	s.NDRStatus = status
	if action != "" {
		s.ResolutionAction = action
	}
	if optedOut {
		s.OptedOut = true
	}
	if humanTakeover {
		s.HumanTakeover = true
	}
	cp := *s
	return &cp, nil
}

func (m *MemoryRepo) UpdateShipmentAddress(_ context.Context, awb, line1, landmark, city, pincode string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.shipments[awb]
	s.AddressLine1 = line1
	s.AddressLandmark = landmark
	s.AddressCity = city
	s.AddressPincode = pincode
	return nil
}

func (m *MemoryRepo) UpdateShipmentPaymentMode(_ context.Context, awb, mode string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.shipments[awb].PaymentMode = mode
	return nil
}

func (m *MemoryRepo) SetHumanTakeover(_ context.Context, awb string, enabled bool) (*Shipment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.shipments[awb]
	s.HumanTakeover = enabled
	cp := *s
	return &cp, nil
}

func (m *MemoryRepo) IncrementReminder(_ context.Context, awb string) (*Shipment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.shipments[awb]
	s.ReminderCount++
	cp := *s
	return &cp, nil
}

func (m *MemoryRepo) UpsertConversation(_ context.Context, conv Conversation) (*Conversation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.convsByAWB[conv.AWB]; ok {
		existing.Language = conv.Language
		if len(conv.TMSAPIKeyEnc) > 0 {
			existing.TMSAPIKeyEnc = conv.TMSAPIKeyEnc
		}
		cp := *existing
		return &cp, nil
	}
	conv.Status = "active"
	conv.CreatedAt = time.Now()
	cp := conv
	m.convsByID[conv.ID] = &cp
	m.convsByAWB[conv.AWB] = &cp
	out := cp
	return &out, nil
}

func (m *MemoryRepo) GetConversationByID(_ context.Context, id string) (*Conversation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.convsByID[id]
	if !ok {
		return nil, fmt.Errorf("conversation %s not found", id)
	}
	cp := *c
	return &cp, nil
}

func (m *MemoryRepo) GetConversationByAWB(_ context.Context, awb string) (*Conversation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.convsByAWB[awb]
	if !ok {
		return nil, fmt.Errorf("conversation for %s not found", awb)
	}
	cp := *c
	return &cp, nil
}

func (m *MemoryRepo) UpdateConversationState(_ context.Context, id, lang, status string, pending json.RawMessage, outcome string, addCostINR float64, unitTokensEnc []byte) (*Conversation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.convsByID[id]
	c.Language = lang
	c.Status = status
	c.PendingAction = pending
	if outcome != "" {
		c.LastOutcome = outcome
	}
	c.TotalCostINR += addCostINR
	c.UnitTokensEnc = unitTokensEnc
	cp := *c
	return &cp, nil
}

func (m *MemoryRepo) InsertMessage(_ context.Context, msg Message) (*Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextMsgID++
	msg.ID = m.nextMsgID
	msg.CreatedAt = time.Now()
	m.messages[msg.ConversationID] = append(m.messages[msg.ConversationID], msg)
	cp := msg
	return &cp, nil
}

func (m *MemoryRepo) ListMessages(_ context.Context, convID string) ([]Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	src := m.messages[convID]
	out := make([]Message, len(src))
	copy(out, src)
	return out, nil
}

func (m *MemoryRepo) InsertTimeline(_ context.Context, _, _, _, _ string, _ map[string]any) error {
	return nil
}

func (m *MemoryRepo) GetTMSWrite(_ context.Context, key string) (*TMSWriteRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec, ok := m.writes[key]; ok {
		cp := *rec
		return &cp, nil
	}
	return nil, nil
}

func (m *MemoryRepo) RecordTMSWritePending(_ context.Context, key, _, _ string, _ json.RawMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.writes[key]; !ok {
		m.writes[key] = &TMSWriteRecord{IdempotencyKey: key, Status: "pending"}
	}
	return nil
}

func (m *MemoryRepo) UpdateTMSWriteResult(_ context.Context, key, status string, _ int32, respBody json.RawMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes[key] = &TMSWriteRecord{IdempotencyKey: key, Status: status, ResponseBody: respBody}
	return nil
}

func (m *MemoryRepo) GetBrandPolicy(_ context.Context, brand string) BrandPolicy {
	return BrandPolicy{
		Brand:              brand,
		AllowPrepaidSwitch: true,
		MaxReattemptDays:   3,
		SupportContact:     "Gurugram NDR Desk",
		CustomTone:         "polite, concise, helpful",
	}
}
