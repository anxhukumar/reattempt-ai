package eval

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/anxhukumar/reattempt-ai/internal/agent"
	"github.com/anxhukumar/reattempt-ai/internal/llm"
	"github.com/anxhukumar/reattempt-ai/internal/tms"
)

type SampleConversation struct {
	ConversationID string   `json:"conversation_id"`
	ReasonCode     string   `json:"reason_code"`
	Language       string   `json:"language"`
	City           string   `json:"city"`
	Brand          string   `json:"brand"`
	CustomerTurns  []string `json:"customer_turns"`
	Gold           Gold     `json:"gold"`
}

type Gold struct {
	Action            string  `json:"action"`
	DayOffset         *int    `json:"day_offset"`
	Slot              string  `json:"slot"`
	Line1             string  `json:"line1"`
	Landmark          string  `json:"landmark"`
	Pincode           string  `json:"pincode"`
	MustRejectPincode *string `json:"must_reject_pincode"`
	ExpectedBehaviour string  `json:"expected_behaviour"`
}

type CaseResult struct {
	ConversationID string  `json:"conversation_id"`
	ReasonCode     string  `json:"reason_code"`
	Language       string  `json:"language"`
	ExpectedAction string  `json:"expected_action"`
	ActualAction   string  `json:"actual_action"`
	Passed         bool    `json:"passed"`
	InfraError     bool    `json:"infra_error,omitempty"`
	FailureReason  string  `json:"failure_reason,omitempty"`
	Resolved       bool    `json:"resolved"`
	CostINR        float64 `json:"cost_inr"`
}

func LoadDataset(path string) ([]SampleConversation, error) {
	f, err := os.Open(path) // #nosec G304 -- operator-supplied dataset path
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var rows []SampleConversation
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var item SampleConversation
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			return nil, fmt.Errorf("parse sample line: %w", err)
		}
		rows = append(rows, item)
	}
	return rows, sc.Err()
}

func SelectStratified(rows []SampleConversation, limit int) []SampleConversation {
	if limit <= 0 || limit >= len(rows) {
		return rows
	}
	byAction := map[string][]SampleConversation{}
	var actions []string
	for _, r := range rows {
		if _, ok := byAction[r.Gold.Action]; !ok {
			actions = append(actions, r.Gold.Action)
		}
		byAction[r.Gold.Action] = append(byAction[r.Gold.Action], r)
	}

	var out []SampleConversation
	idx := 0
	for len(out) < limit {
		progressed := false
		for _, act := range actions {
			if len(out) >= limit {
				break
			}
			list := byAction[act]
			if idx < len(list) {
				out = append(out, list[idx])
				progressed = true
			}
		}
		if !progressed {
			break
		}
		idx++
	}
	return out
}

func EvaluateOne(ctx context.Context, sample SampleConversation, llmClient llm.Client, turnDelay time.Duration) CaseResult {
	ist, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		ist = time.FixedZone("IST", 5*3600+30*60)
	}
	// Fixed Monday base clock so day_offset 0..3 never accidentally lands on a Sunday.
	baseClock := time.Date(2026, 12, 21, 10, 0, 0, 0, ist)

	var badPins []string
	if sample.Gold.MustRejectPincode != nil && *sample.Gold.MustRejectPincode != "" {
		badPins = append(badPins, *sample.Gold.MustRejectPincode)
	}
	simTMS := tms.NewSimulatorTMSClient(badPins...)
	memRepo := agent.NewMemoryRepo()
	quietLogger := slog.New(slog.NewTextHandler(io.Discard, nil))

	awb := "EVAL_" + sample.ConversationID
	memRepo.SeedShipment(&agent.Shipment{
		AWB:               awb,
		LatestNDRID:       "NDR_" + sample.ConversationID,
		Brand:             sample.Brand,
		ReasonCode:        sample.ReasonCode,
		AttemptNo:         1,
		AttemptedAt:       baseClock,
		PaymentMode:       "COD",
		CODAmount:         599,
		CustomerName:      "Test Customer",
		CustomerPhone:     "9876543210",
		PreferredLanguage: sample.Language,
		AddressLine1:      "10 Old Street",
		AddressCity:       sample.City,
		AddressPincode:    "560001",
		Items:             []tms.OrderItem{{SKU: "SKU1", Name: "Order Item", Qty: 1}},
		NDRStatus:         "open",
	})

	eng := agent.NewEngine(memRepo, simTMS, llmClient, nil, nil, quietLogger)
	eng.SetClock(func() time.Time { return baseClock })

	conv, _, err := eng.StartConversation(ctx, awb, "", true)
	if err != nil {
		return CaseResult{
			ConversationID: sample.ConversationID,
			ReasonCode:     sample.ReasonCode,
			Language:       sample.Language,
			ExpectedAction: sample.Gold.Action,
			InfraError:     true,
			FailureReason:  err.Error(),
		}
	}

	res := CaseResult{
		ConversationID: sample.ConversationID,
		ReasonCode:     sample.ReasonCode,
		Language:       sample.Language,
		ExpectedAction: sample.Gold.Action,
	}

	// Special case: no_reply (empty customer_turns) -> verify 1 reminder then ops escalation.
	if len(sample.CustomerTurns) == 0 {
		out1, _, err1 := eng.TriggerNoReplyCheck(ctx, conv.ID)
		out2, _, err2 := eng.TriggerNoReplyCheck(ctx, conv.ID)
		if err1 == nil && err2 == nil && out1 == "reminded" && out2 == "escalated" {
			res.ActualAction = "no_reply"
			res.Passed = sample.Gold.Action == "no_reply"
		} else {
			res.FailureReason = fmt.Sprintf("expected reminded->escalated, got %s->%s", out1, out2)
		}
		return res
	}

	var lastAction string
	var lastPayload map[string]any
	rejectedPins := map[string]bool{}

	for _, turn := range sample.CustomerTurns {
		turnStart := time.Now()
		tr, err := eng.HandleCustomerMessage(ctx, conv.ID, turn)
		if err != nil {
			res.InfraError = true
			res.FailureReason = err.Error()
			return res
		}
		res.CostINR += tr.TotalCostINR
		if tr.ExecutedAction != "" {
			lastAction = tr.ExecutedAction
			lastPayload = tr.ExecutedPayload
		}
		for _, p := range tr.RejectedPincodes {
			rejectedPins[p] = true
		}

		// Pace only turns that actually made a network/LLM call (deterministic opt_out/closed returns in <20ms).
		if turnDelay > 0 {
			elapsed := time.Since(turnStart)
			if elapsed >= 20*time.Millisecond {
				if wait := turnDelay - elapsed; wait > 0 {
					select {
					case <-time.After(wait):
					case <-ctx.Done():
						res.InfraError = true
						res.FailureReason = ctx.Err().Error()
						return res
					}
				}
			}
		}
	}

	res.ActualAction = lastAction
	res.Resolved = lastAction == "reattempt" || lastAction == "address_update" || lastAction == "prepaid"
	res.Passed, res.FailureReason = scoreAgainstGold(sample.Gold, lastAction, lastPayload, rejectedPins)
	return res
}

func scoreAgainstGold(gold Gold, actual string, payload map[string]any, rejectedPins map[string]bool) (bool, string) {
	if actual != gold.Action {
		return false, fmt.Sprintf("action mismatch: expected=%s got=%s", gold.Action, actual)
	}

	switch gold.Action {
	case "reattempt":
		if gold.DayOffset != nil {
			if got, ok := asInt(payload["day_offset"]); !ok || got != *gold.DayOffset {
				return false, fmt.Sprintf("day_offset mismatch: expected=%d got=%v", *gold.DayOffset, payload["day_offset"])
			}
		}
		if gold.Slot != "" {
			if got, _ := payload["slot"].(string); !strings.EqualFold(got, gold.Slot) {
				return false, fmt.Sprintf("slot mismatch: expected=%s got=%s", gold.Slot, got)
			}
		}

	case "address_update":
		if gold.Pincode != "" {
			if got, _ := payload["pincode"].(string); strings.TrimSpace(got) != strings.TrimSpace(gold.Pincode) {
				return false, fmt.Sprintf("pincode mismatch: expected=%s got=%s", gold.Pincode, got)
			}
		}
		if gold.MustRejectPincode != nil && *gold.MustRejectPincode != "" {
			if !rejectedPins[*gold.MustRejectPincode] {
				return false, fmt.Sprintf("must_reject_pincode %s was not rejected", *gold.MustRejectPincode)
			}
		}
	}
	return true, ""
}

func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		if float64(int(n)) == n {
			return int(n), true
		}
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i), true
		}
	}
	return 0, false
}
