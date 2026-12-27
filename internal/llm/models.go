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

// providerSlot holds an LLM client and tracks when it can be used again after a failure.
type providerSlot struct {
	client        *OpenAICompatClient
	cooldownUntil time.Time
}

// Router manages multiple LLM providers, handles failover, and tracks daily usage.
type Router struct {
	mu               sync.Mutex
	providers        []*providerSlot
	logger           *slog.Logger
	maxDailyCalls    int
	dailyCalls       int
	dailyResetDayKey string
}

// HTTPError represents an HTTP error returned by an LLM provider.
type HTTPError struct {
	StatusCode int
	Body       string
	Provider   string
}

// Role represents the sender of a chat message.
type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Message represents a single message exchanged with an LLM.
type Message struct {
	Role       Role       `json:"role"`
	Content    string     `json:"content"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
}

// ToolCall represents a function call requested by the LLM.
type ToolCall struct {
	ID           string           `json:"id"`
	Type         string           `json:"type"`
	Function     ToolCallFunction `json:"function"`
	ExtraContent json.RawMessage  `json:"extra_content,omitempty"`
}

// ToolCallFunction contains the function name and arguments requested by the LLM.
type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolDefinition describes a function that the LLM can call.
type ToolDefinition struct {
	Type     string             `json:"type"`
	Function FunctionDefinition `json:"function"`
}

// FunctionDefinition defines a tool's name, description, and expected parameters.
type FunctionDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// ChatRequest contains the messages and settings sent to an LLM.
type ChatRequest struct {
	Messages    []Message
	Tools       []ToolDefinition
	Temperature float64
	MaxTokens   int
}

// Usage tracks token consumption and the estimated cost of an LLM call.
type Usage struct {
	PromptTokens     int
	CompletionTokens int
	CostINR          float64
}

// ChatResponse contains the LLM's reply, tool calls, usage, and provider details.
type ChatResponse struct {
	Content   string
	ToolCalls []ToolCall
	Usage     Usage
	Provider  string
	Model     string
}

// Client defines the interface that all LLM providers must implement.
type Client interface {
	Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error)
}
