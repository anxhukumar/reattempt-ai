package llm

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"
)

var ErrDailyBudgetExceeded = errors.New("daily llm call budget exceeded")

type providerSlot struct {
	client        *OpenAICompatClient
	cooldownUntil time.Time
}

type Router struct {
	mu               sync.Mutex
	providers        []*providerSlot
	logger           *slog.Logger
	maxDailyCalls    int
	dailyCalls       int
	dailyResetDayKey string
}

type HTTPError struct {
	StatusCode int
	Body       string
	Provider   string
}

type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

type Message struct {
	Role       Role       `json:"role"`
	Content    string     `json:"content"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
}

type ToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function ToolCallFunction `json:"function"`
}

type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type ToolDefinition struct {
	Type     string             `json:"type"`
	Function FunctionDefinition `json:"function"`
}

type FunctionDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type ChatRequest struct {
	Messages    []Message
	Tools       []ToolDefinition
	Temperature float64
	MaxTokens   int
}

type Usage struct {
	PromptTokens     int
	CompletionTokens int
	CostINR          float64
}

type ChatResponse struct {
	Content   string
	ToolCalls []ToolCall
	Usage     Usage
	Provider  string
	Model     string
}

type Client interface {
	Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error)
}
