package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/anxhukumar/reattempt-ai/internal/config"
)

var geminiSkipThoughtSig = json.RawMessage(`{"google":{"thought_signature":"skip_thought_signature_validator"}}`)

func (e *HTTPError) Error() string {
	return fmt.Sprintf("llm provider %s returned %d: %s", e.Provider, e.StatusCode, e.Body)
}

// OpenAICompatClient sends requests to providers that support the OpenAI-compatible API.
type OpenAICompatClient struct {
	cfg        config.LLMProviderConfig
	usdToINR   float64
	httpClient *http.Client
}

// NewOpenAICompatClient creates an LLM client with provider settings and an HTTP timeout.
func NewOpenAICompatClient(cfg config.LLMProviderConfig, usdToINR float64) *OpenAICompatClient {
	if usdToINR <= 0 {
		usdToINR = 85.0
	}
	return &OpenAICompatClient{
		cfg:      cfg,
		usdToINR: usdToINR,
		httpClient: &http.Client{
			Timeout: 35 * time.Second,
		},
	}
}

// Name returns the configured name of the LLM provider.
func (c *OpenAICompatClient) Name() string { return c.cfg.Name }

func (c *OpenAICompatClient) isGemini() bool {
	return strings.Contains(strings.ToLower(c.cfg.BaseURL), "googleapis.com") ||
		strings.Contains(strings.ToLower(c.cfg.Name), "gemini")
}

// prepareMessages returns a provider-safe copy of msgs without mutating the caller's slice.
// Gemini keeps extra_content verbatim;
// non-Gemini providers strip extra_content so strict gateways don't reject unknown fields.
func (c *OpenAICompatClient) prepareMessages(msgs []Message) []Message {
	isGem := c.isGemini()
	out := make([]Message, len(msgs))
	for i, m := range msgs {
		out[i] = m
		if len(m.ToolCalls) == 0 {
			continue
		}
		tcs := make([]ToolCall, len(m.ToolCalls))
		hasSig := false
		for j, tc := range m.ToolCalls {
			if isGem {
				if len(tc.ExtraContent) > 0 {
					hasSig = true
				}
			} else {
				tc.ExtraContent = nil
			}
			tcs[j] = tc
		}
		if isGem && m.Role == RoleAssistant && !hasSig {
			tcs[0].ExtraContent = geminiSkipThoughtSig
		}
		out[i].ToolCalls = tcs
	}
	return out
}

// Chat sends a chat request to the provider and returns its response with token usage and estimated cost.
func (c *OpenAICompatClient) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	payload := map[string]any{
		"model":       c.cfg.Model,
		"messages":    c.prepareMessages(req.Messages),
		"stream":      false, // Non-streaming avoids Gemini OpenAI-compat tool_calls quirks.
		"temperature": req.Temperature,
	}
	if req.MaxTokens > 0 {
		payload["max_tokens"] = req.MaxTokens
	}
	if len(req.Tools) > 0 {
		payload["tools"] = req.Tools
		payload["tool_choice"] = "auto"
	}

	rawReq, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal llm request: %w", err)
	}

	endpoint := strings.TrimRight(c.cfg.BaseURL, "/") + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return nil, fmt.Errorf("build llm request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("llm http error (%s): %w", c.cfg.Name, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("read llm body: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &HTTPError{StatusCode: resp.StatusCode, Body: string(body), Provider: c.cfg.Name}
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content   string     `json:"content"`
				ToolCalls []ToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode llm response (%s): %w", c.cfg.Name, err)
	}
	if len(parsed.Choices) == 0 {
		return nil, fmt.Errorf("llm provider %s returned empty choices", c.cfg.Name)
	}

	costUSD := (float64(parsed.Usage.PromptTokens)/1_000_000.0)*c.cfg.InputUSDPer1M +
		(float64(parsed.Usage.CompletionTokens)/1_000_000.0)*c.cfg.OutputUSDPer1M

	return &ChatResponse{
		Content:   strings.TrimSpace(parsed.Choices[0].Message.Content),
		ToolCalls: parsed.Choices[0].Message.ToolCalls,
		Usage: Usage{
			PromptTokens:     parsed.Usage.PromptTokens,
			CompletionTokens: parsed.Usage.CompletionTokens,
			CostINR:          costUSD * c.usdToINR,
		},
		Provider: c.cfg.Name,
		Model:    c.cfg.Model,
	}, nil
}
