package tms

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	maxRetries          = 3
	baseRetryDelay      = 500 * time.Millisecond
	maxTMSResponseBytes = 4 << 20 // 4 MiB
)

var ErrNotFound = errors.New("tms resource not found")

type DelliveryClient struct {
	baseURL       string
	defaultAPIKey string
	httpClient    *http.Client
	limiter       *KeyedRateLimiter
	logger        *slog.Logger
}

// NewDelliveryClient creates a TMS client with authentication, HTTP timeout, rate limiter, and logger.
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

// ListOpenNDRs fetches open NDR events from the TMS API with pagination.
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
	return &NDRListPage{Items: raw.Data, NextPage: raw.NextPage}, nil
}

// GetNDRByAWB fetches the NDR event associated with a shipment AWB.
func (c *DelliveryClient) GetNDRByAWB(ctx context.Context, apiKey, awb string) (*NDREvent, error) {
	path := fmt.Sprintf("/v1/ndr?awb=%s", url.QueryEscape(awb))
	body, err := c.doJSON(ctx, http.MethodGet, path, apiKey, PriorityHigh, nil, "")
	if err != nil {
		return nil, err
	}

	var wrapped struct {
		Data []NDREvent `json:"data"`
	}
	if err := json.Unmarshal(body, &wrapped); err == nil && len(wrapped.Data) > 0 {
		return &wrapped.Data[0], nil
	}

	var single NDREvent
	if err := json.Unmarshal(body, &single); err == nil && single.AWB != "" {
		return &single, nil
	}

	return nil, fmt.Errorf("%w: no NDR found for awb %s", ErrNotFound, awb)
}

// GetShipmentRaw fetches shipment details and returns the raw JSON response.
func (c *DelliveryClient) GetShipmentRaw(ctx context.Context, apiKey, awb string) (json.RawMessage, error) {
	path := fmt.Sprintf("/v1/shipments/%s", url.PathEscape(awb))
	body, err := c.doJSON(ctx, http.MethodGet, path, apiKey, PriorityHigh, nil, "")
	if err != nil {
		return nil, err
	}
	return json.RawMessage(body), nil
}

// CheckPincode checks whether a pincode is serviceable by the TMS.
func (c *DelliveryClient) CheckPincode(ctx context.Context, apiKey, pincode string) (*PincodeResult, error) {
	path := fmt.Sprintf("/v1/pincodes/%s", url.PathEscape(strings.TrimSpace(pincode)))
	body, err := c.doJSON(ctx, http.MethodGet, path, apiKey, PriorityHigh, nil, "")
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return &PincodeResult{Pincode: pincode, Serviceable: false, Reason: "pincode not found"}, nil
		}
		return nil, err
	}

	// Support both flat {"serviceable": true} and wrapped {"data": {"serviceable": true}}.
	var wrapped struct {
		Data *PincodeResult `json:"data"`
	}
	if err := json.Unmarshal(body, &wrapped); err == nil && wrapped.Data != nil {
		if wrapped.Data.Pincode == "" {
			wrapped.Data.Pincode = pincode
		}
		return wrapped.Data, nil
	}

	var res PincodeResult
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, fmt.Errorf("decode /v1/pincodes response: %w", err)
	}
	if res.Pincode == "" {
		res.Pincode = pincode
	}
	return &res, nil
}

// ScheduleReattempt schedules another delivery attempt for a shipment.
func (c *DelliveryClient) ScheduleReattempt(ctx context.Context, apiKey, awb string, req ReattemptRequest, idempotencyKey string) (json.RawMessage, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/v1/shipments/%s/reattempt", url.PathEscape(awb))
	body, err := c.doJSON(ctx, http.MethodPost, path, apiKey, PriorityHigh, payload, idempotencyKey)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(body), nil
}

// UpdateAddress updates the delivery address of a shipment.
func (c *DelliveryClient) UpdateAddress(ctx context.Context, apiKey, awb string, req UpdateAddressRequest, idempotencyKey string) (json.RawMessage, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/v1/shipments/%s/address", url.PathEscape(awb))
	body, err := c.doJSON(ctx, http.MethodPost, path, apiKey, PriorityHigh, payload, idempotencyKey)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(body), nil
}

// SwitchToPrepaid changes the shipment payment mode to prepaid.
func (c *DelliveryClient) SwitchToPrepaid(ctx context.Context, apiKey, awb, idempotencyKey string) (json.RawMessage, error) {
	payload, _ := json.Marshal(map[string]string{"mode": "prepaid"})
	path := fmt.Sprintf("/v1/shipments/%s/payment-mode", url.PathEscape(awb))
	body, err := c.doJSON(ctx, http.MethodPost, path, apiKey, PriorityHigh, payload, idempotencyKey)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(body), nil
}

// MarkRTO marks a shipment for return to origin with the given reason.
func (c *DelliveryClient) MarkRTO(ctx context.Context, apiKey, awb, reason, idempotencyKey string) (json.RawMessage, error) {
	if reason == "" {
		reason = "customer_requested_rto"
	}
	payload, _ := json.Marshal(map[string]string{"reason": reason})
	path := fmt.Sprintf("/v1/shipments/%s/rto", url.PathEscape(awb))
	body, err := c.doJSON(ctx, http.MethodPost, path, apiKey, PriorityHigh, payload, idempotencyKey)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(body), nil
}

// OptOut opts a shipment out of further NDR handling.
func (c *DelliveryClient) OptOut(ctx context.Context, apiKey, awb, idempotencyKey string) (json.RawMessage, error) {
	path := fmt.Sprintf("/v1/shipments/%s/opt-out", url.PathEscape(awb))
	body, err := c.doJSON(ctx, http.MethodPost, path, apiKey, PriorityHigh, []byte(`{}`), idempotencyKey)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(body), nil
}

// CreateSandboxNDR creates a new NDR event in the TMS sandbox for testing.
func (c *DelliveryClient) CreateSandboxNDR(ctx context.Context, apiKey string, req SandboxNDRRequest) (*NDREvent, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	body, err := c.doJSON(ctx, http.MethodPost, "/v1/sandbox/ndr", apiKey, PriorityHigh, payload, "")
	if err != nil {
		return nil, err
	}
	var wrapped struct {
		Data *NDREvent `json:"data"`
	}
	if err := json.Unmarshal(body, &wrapped); err == nil && wrapped.Data != nil && wrapped.Data.AWB != "" {
		return wrapped.Data, nil
	}
	var evt NDREvent
	if err := json.Unmarshal(body, &evt); err != nil {
		return nil, fmt.Errorf("decode /v1/sandbox/ndr response: %w", err)
	}
	return &evt, nil
}

// doJSON sends an authenticated TMS API request with rate limiting and retries.
func (c *DelliveryClient) doJSON(
	ctx context.Context,
	method string,
	path string,
	apiKey string,
	prio Priority,
	payload []byte,
	idempotencyKey string,
) ([]byte, error) {
	key := apiKey
	if key == "" {
		key = c.defaultAPIKey
	}

	fullURL := c.baseURL + path
	var lastErr error

	for attempt := 0; attempt <= maxRetries; attempt++ {
		if err := c.limiter.Wait(ctx, key, prio); err != nil {
			return nil, fmt.Errorf("rate limiter wait: %w", err)
		}

		var bodyReader io.Reader
		if payload != nil {
			bodyReader = bytes.NewReader(payload)
		}

		req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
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
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read tms response body: %w", readErr)
		}
		if int64(len(respBody)) > maxTMSResponseBytes {
			return nil, fmt.Errorf("tms response exceeded %d bytes", maxTMSResponseBytes)
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return respBody, nil
		}

		if resp.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("%w: %s %s", ErrNotFound, method, path)
		}

		if resp.StatusCode == http.StatusTooManyRequests {
			retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"))
			c.limiter.PauseUntil(key, time.Now().Add(retryAfter))
			c.logger.Warn("tms 429 rate limited", "path", path, "retry_after", retryAfter.String())
			lastErr = fmt.Errorf("tms 429: %s", string(respBody))
			continue
		}

		if resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("tms %d: %s", resp.StatusCode, string(respBody))
			c.logger.Warn("tms 5xx error, retrying", "status", resp.StatusCode, "path", path, "attempt", attempt+1)
			if err := sleepWithBackoff(ctx, attempt); err != nil {
				return nil, err
			}
			continue
		}

		return nil, fmt.Errorf("tms %d on %s %s: %s", resp.StatusCode, method, path, string(respBody))
	}

	return nil, fmt.Errorf("tms request exhausted retries (%s %s): %w", method, path, lastErr)
}

// parseRetryAfter returns the retry delay from the Retry-After header or a default delay.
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

// sleepWithBackoff waits before retrying, using an increasing delay with random jitter.
func sleepWithBackoff(ctx context.Context, attempt int) error {
	delay := baseRetryDelay << attempt
	jitter := time.Duration(rand.IntN(250)) * time.Millisecond // #nosec G404 -- retry jitter only

	timer := time.NewTimer(delay + jitter)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
