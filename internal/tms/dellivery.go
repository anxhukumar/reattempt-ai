package tms

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	maxRetries          = 3
	baseRetryDelay      = 500 * time.Millisecond
	maxTMSResponseBytes = 4 << 20 // 4 MiB
)

// DelliveryClient implements TransportClient.
type DelliveryClient struct {
	baseURL       string
	defaultAPIKey string
	httpClient    *http.Client
	limiter       *KeyedRateLimiter
	logger        *slog.Logger
}

// NewDelliveryClient initializes the rate-limited Dellivery TMS HTTP adapter.
func NewDelliveryClient(baseURL, defaultAPIKey string, logger *slog.Logger) *DelliveryClient {
	return &DelliveryClient{
		baseURL:       strings.TrimRight(baseURL, "/"),
		defaultAPIKey: defaultAPIKey,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
		limiter: NewKeyedRateLimiter(),
		logger:  logger.With("component", "tms_client"),
	}
}

// ListOpenNDRs fetches one paginated slice of open NDRs using PriorityLow so writes stay protected.
func (c *DelliveryClient) ListOpenNDRs(ctx context.Context, apiKey string, page, perPage int) (*NDRListPage, error) {
	path := fmt.Sprintf("/v1/ndr?status=open&page=%d&per_page=%d", page, perPage)
	body, err := c.doJSON(ctx, http.MethodGet, path, apiKey, PriorityLow, nil, "")
	if err != nil {
		return nil, err
	}

	var raw struct {
		Data     []NDREvent `json:"data"`
		NextPage *int       `json:"next_page"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("decode /v1/ndr response: %w", err)
	}

	events := raw.Data

	return &NDRListPage{
		Items:    events,
		NextPage: raw.NextPage,
	}, nil
}

// GetShipmentRaw fetches GET /v1/shipments/{awb} at PriorityHigh (used for write verification).
func (c *DelliveryClient) GetShipmentRaw(ctx context.Context, apiKey, awb string) (json.RawMessage, error) {
	path := fmt.Sprintf("/v1/shipments/%s", awb)
	body, err := c.doJSON(ctx, http.MethodGet, path, apiKey, PriorityHigh, nil, "")
	if err != nil {
		return nil, err
	}
	return json.RawMessage(body), nil
}

// doJSON executes a rate-limited request with 429 Retry-After pause and 5xx backoff.
func (c *DelliveryClient) doJSON(
	ctx context.Context,
	method string,
	path string,
	apiKey string,
	prio Priority,
	payload io.Reader,
	idempotencyKey string,
) ([]byte, error) {
	key := apiKey
	if key == "" {
		key = c.defaultAPIKey
	}

	url := c.baseURL + path
	var lastErr error

	for attempt := 0; attempt <= maxRetries; attempt++ {
		// Wait for rate-limit slot before issuing request.
		if err := c.limiter.Wait(ctx, key, prio); err != nil {
			return nil, fmt.Errorf("rate limiter wait: %w", err)
		}

		req, err := http.NewRequestWithContext(ctx, method, url, payload)
		if err != nil {
			return nil, fmt.Errorf("build tms request: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Accept", "application/json")
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if idempotencyKey != "" {
			req.Header.Set("Idempotency-Key", idempotencyKey)
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
			c.logger.Warn("tms transport error, retrying", "method", method, "path", path, "attempt", attempt+1, "err", err)
			if err := sleepWithBackoff(ctx, attempt); err != nil {
				return nil, err
			}
			continue
		}

		respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxTMSResponseBytes+1))
		resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read tms response body: %w", readErr)
		}
		if int64(len(respBody)) > maxTMSResponseBytes {
			return nil, fmt.Errorf("tms response exceeded %d bytes", maxTMSResponseBytes)
		}

		// Handle 2xx success.
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return respBody, nil
		}

		// Handle 429 Too Many Requests: honor Retry-After across all goroutines on this key.
		if resp.StatusCode == http.StatusTooManyRequests {
			retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"))
			c.limiter.PauseUntil(key, time.Now().Add(retryAfter))
			c.logger.Warn("tms 429 rate limited", "path", path, "retry_after", retryAfter.String())
			lastErr = fmt.Errorf("tms 429: %s", string(respBody))
			continue
		}

		// Handle 5xx transient server errors with exponential backoff + jitter.
		if resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("tms %d: %s", resp.StatusCode, string(respBody))
			c.logger.Warn("tms 5xx error, retrying", "status", resp.StatusCode, "path", path, "attempt", attempt+1)
			if err := sleepWithBackoff(ctx, attempt); err != nil {
				return nil, err
			}
			continue
		}

		// Non-retryable 4xx error.
		return nil, fmt.Errorf("tms %d on %s %s: %s", resp.StatusCode, method, path, string(respBody))
	}

	return nil, fmt.Errorf("tms request exhausted retries (%s %s): %w", method, path, lastErr)
}

func parseRetryAfter(header string) time.Duration {
	if header == "" {
		return 5 * time.Second
	}
	if secs, err := strconv.Atoi(strings.TrimSpace(header)); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(header); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 5 * time.Second
}

func sleepWithBackoff(ctx context.Context, attempt int) error {
	// 500ms, 1s, 2s + up to 250ms jitter
	delay := baseRetryDelay << attempt
	jitter := time.Duration(rand.IntN(250)) * time.Millisecond

	timer := time.NewTimer(delay + jitter)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
