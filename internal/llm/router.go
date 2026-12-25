package llm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/anxhukumar/reattempt-ai/internal/config"
)

// NewRouter creates an LLM router with the configured providers and daily call limit.
func NewRouter(cfgs []config.LLMProviderConfig, usdToINR float64, maxDailyCalls int, logger *slog.Logger) *Router {
	slots := make([]*providerSlot, 0, len(cfgs))
	for _, c := range cfgs {
		slots = append(slots, &providerSlot{
			client: NewOpenAICompatClient(c, usdToINR),
		})
	}
	return &Router{
		providers:        slots,
		logger:           logger.With("component", "llm_router"),
		maxDailyCalls:    maxDailyCalls,
		dailyResetDayKey: time.Now().UTC().Format("2006-01-02"),
	}
}

// CallsToday returns the number of LLM calls made today.
func (r *Router) CallsToday() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rotateDayLocked()
	return r.dailyCalls
}

// rotateDayLocked resets the daily call counter when the UTC date changes.
func (r *Router) rotateDayLocked() {
	today := time.Now().UTC().Format("2006-01-02")
	if r.dailyResetDayKey != today {
		r.dailyResetDayKey = today
		r.dailyCalls = 0
	}
}

// Chat sends a request through available providers, falling back to others when a provider fails.
func (r *Router) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	r.mu.Lock()
	r.rotateDayLocked()
	if r.maxDailyCalls > 0 && r.dailyCalls >= r.maxDailyCalls {
		r.mu.Unlock()
		return nil, ErrDailyBudgetExceeded
	}
	r.dailyCalls++
	r.mu.Unlock()

	var lastErr error
	now := time.Now()

	// Pass 1: try providers not in cooldown; Pass 2: if all in cooldown, try all anyway.
	for pass := 0; pass < 2; pass++ {
		triedAny := false
		for _, slot := range r.providers {
			r.mu.Lock()
			inCooldown := now.Before(slot.cooldownUntil)
			r.mu.Unlock()
			if pass == 0 && inCooldown {
				continue
			}
			triedAny = true

			resp, err := slot.client.Chat(ctx, req)
			if err == nil {
				return resp, nil
			}
			lastErr = err
			r.markFailure(slot, err)
		}
		if pass == 0 && triedAny {
			// Already failed all non-cooldown providers; fall through to pass 1 only if any were skipped.
			continue
		}
		break
	}

	return nil, fmt.Errorf("all llm providers failed: %w", lastErr)
}

// markFailure puts a failed provider into cooldown based on the type of error.
func (r *Router) markFailure(slot *providerSlot, err error) {
	var httpErr *HTTPError
	cooldown := 30 * time.Second
	if errors.As(err, &httpErr) {
		switch httpErr.StatusCode {
		case 429:
			cooldown = 60 * time.Second
		case 401, 402, 403:
			// Expired key / exhausted free credits — step aside for 1 hour.
			cooldown = 1 * time.Hour
		default:
			if httpErr.StatusCode >= 500 {
				cooldown = 20 * time.Second
			}
		}
	}

	r.mu.Lock()
	slot.cooldownUntil = time.Now().Add(cooldown)
	r.mu.Unlock()

	r.logger.Warn("llm provider failed; failing over",
		"provider", slot.client.Name(),
		"cooldown", cooldown.String(),
		"err", err,
	)
}
