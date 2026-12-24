package tms

import (
	"context"
	"sync"
	"time"
)

// Priority distinguishes interactive writes from background reads.
type Priority int

const (
	PriorityHigh Priority = iota // POST writes, pincode checks, shipment verification
	PriorityLow                  // Startup backfill and periodic backup polling
)

const (
	maxRequestsPerMinute = 26 // Safety margin below Dellivery's 30 RPM cap
	writeReserveFloor    = 12 // Always keep 12 RPM free for PriorityHigh writes
	windowDuration       = 60 * time.Second
	lowPriorityMinGap    = 2 * time.Second
)

// KeyedRateLimiter enforces per-API-key rate limits with write reservation.
type KeyedRateLimiter struct {
	mu       sync.Mutex
	limiters map[string]*keyBucket
}

type keyBucket struct {
	mu          sync.Mutex
	timestamps  []time.Time // Sliding 60s window of granted requests
	pausedUntil time.Time   // Set when TMS returns 429 + Retry-After
	lastLowAt   time.Time   // Prevents background polling bursts
}

// NewKeyedRateLimiter creates a new per-API-key rate limiter.
func NewKeyedRateLimiter() *KeyedRateLimiter {
	return &KeyedRateLimiter{
		limiters: make(map[string]*keyBucket),
	}
}

func (k *KeyedRateLimiter) bucketFor(apiKey string) *keyBucket {
	k.mu.Lock()
	defer k.mu.Unlock()

	b, ok := k.limiters[apiKey]
	if !ok {
		b = &keyBucket{}
		k.limiters[apiKey] = b
	}
	return b
}

// PauseUntil pauses all requests for apiKey until the given time (on HTTP 429).
func (k *KeyedRateLimiter) PauseUntil(apiKey string, until time.Time) {
	b := k.bucketFor(apiKey)
	b.mu.Lock()
	defer b.mu.Unlock()

	if until.After(b.pausedUntil) {
		b.pausedUntil = until
	}
}

// Wait blocks until a slot is available for apiKey at the requested priority or ctx cancels.
func (k *KeyedRateLimiter) Wait(ctx context.Context, apiKey string, prio Priority) error {
	b := k.bucketFor(apiKey)

	for {
		waitDur := b.tryAcquire(prio)
		if waitDur <= 0 {
			return nil
		}

		timer := time.NewTimer(waitDur)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// tryAcquire grants a token immediately (returning 0) or returns how long to sleep.
func (b *keyBucket) tryAcquire(prio Priority) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()

	now := time.Now()

	// Respect server-mandated 429 Retry-After pause first.
	if now.Before(b.pausedUntil) {
		return time.Until(b.pausedUntil) + 50*time.Millisecond
	}

	// Evict timestamps older than 60s.
	cutoff := now.Add(-windowDuration)
	validIdx := 0
	for validIdx < len(b.timestamps) && b.timestamps[validIdx].Before(cutoff) {
		validIdx++
	}
	if validIdx > 0 {
		b.timestamps = b.timestamps[validIdx:]
	}

	// Determine allowed budget based on priority.
	allowedCap := maxRequestsPerMinute
	if prio == PriorityLow {
		allowedCap = maxRequestsPerMinute - writeReserveFloor // 14 RPM max for background reads

		// Enforce smooth pacing between background pages.
		if gap := b.lastLowAt.Add(lowPriorityMinGap).Sub(now); gap > 0 {
			return gap
		}
	}

	if len(b.timestamps) < allowedCap {
		b.timestamps = append(b.timestamps, now)
		if prio == PriorityLow {
			b.lastLowAt = now
		}
		return 0
	}

	// Wait until the oldest relevant timestamp rolls out of the 60s window.
	oldest := b.timestamps[0]
	wait := oldest.Add(windowDuration).Sub(now)
	if wait < 100*time.Millisecond {
		wait = 100 * time.Millisecond
	}
	return wait
}
