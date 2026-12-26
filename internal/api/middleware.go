package api

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type ipRateLimiter struct {
	mu       sync.Mutex
	buckets  map[string][]time.Time
	limit    int
	window   time.Duration
	stopCh   chan struct{}
	stopOnce sync.Once
}

func newIPRateLimiter(limit int, window time.Duration) *ipRateLimiter {
	l := &ipRateLimiter{
		buckets: make(map[string][]time.Time),
		limit:   limit,
		window:  window,
		stopCh:  make(chan struct{}),
	}

	// Only spawn the background cleaner when rate limiting is active.
	if limit > 0 && window > 0 {
		cleanupInterval := window * 2
		if cleanupInterval < time.Minute {
			cleanupInterval = time.Minute
		}
		go l.cleanupLoop(cleanupInterval)
	}

	return l
}

// Stop halts the background stale-IP cleanup goroutine (safe to call multiple times).
func (l *ipRateLimiter) Stop() {
	if l == nil {
		return
	}
	l.stopOnce.Do(func() {
		close(l.stopCh)
	})
}

func (l *ipRateLimiter) cleanupLoop(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			l.cleanup()
		case <-l.stopCh:
			return
		}
	}
}

// cleanup removes IPs whose latest request has aged past the sliding window.
func (l *ipRateLimiter) cleanup() {
	l.mu.Lock()
	defer l.mu.Unlock()

	cutoff := time.Now().Add(-l.window)
	deleted := 0

	for ip, ts := range l.buckets {
		// Timestamps are appended chronologically; if the newest one is expired, all are expired.
		if len(ts) == 0 || !ts[len(ts)-1].After(cutoff) {
			delete(l.buckets, ip)
			deleted++
		}
	}

	// Reallocate an empty map so Go can reclaim previously grown map buckets.
	if deleted > 0 && len(l.buckets) == 0 {
		l.buckets = make(map[string][]time.Time)
	}
}

func (l *ipRateLimiter) allow(ip string) bool {
	if l.limit <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-l.window)
	ts := l.buckets[ip]
	i := 0

	for i < len(ts) && !ts[i].After(cutoff) {
		i++
	}

	// Allocate a fresh backing array so expired timestamps don't pin old memory.
	keep := make([]time.Time, len(ts)-i, len(ts)-i+1)
	copy(keep, ts[i:])

	if len(keep) >= l.limit {
		l.buckets[ip] = keep
		return false
	}
	l.buckets[ip] = append(keep, now)
	return true
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) withRateLimit(lim *ipRateLimiter, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !lim.allow(clientIP(r)) {
			RespondWithWarn(w, s.Logger, "api rate limit exceeded", "too many requests; please slow down", nil, http.StatusTooManyRequests)
			return
		}
		next(w, r)
	}
}

func (s *Server) withCORS(next http.Handler) http.Handler {
	origin := s.Cfg.CORSAllowedOrigin
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Admin-Token")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
