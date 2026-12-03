package catalog

import (
	"context"
	"sync"

	"golang.org/x/time/rate"
)

// HostLimiter enforces per-provider Token Bucket rate limits to prevent 429 bans.
type HostLimiter struct {
	mu       sync.Mutex
	limiters map[string]*rate.Limiter
}

// NewHostLimiter creates a HostLimiter pre-seeded with safe rates for Jikan (2 req/s),
// Shikimori (3 req/s), AniLibria (5 req/s), Cinemeta (5 req/s), and OpenSubtitles (3 req/s).
func NewHostLimiter() *HostLimiter {
	return &HostLimiter{
		limiters: map[string]*rate.Limiter{
			"jikan":         rate.NewLimiter(rate.Limit(2), 2),
			"shikimori":     rate.NewLimiter(rate.Limit(3), 3),
			"anilibria":     rate.NewLimiter(rate.Limit(5), 5),
			"cinemeta":      rate.NewLimiter(rate.Limit(5), 5),
			"opensubtitles": rate.NewLimiter(rate.Limit(3), 3),
		},
	}
}

// SetRate configures a custom rate limit (req/s) for providerName.
func (h *HostLimiter) SetRate(providerName string, rps float64, burst int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if burst < 1 {
		burst = 1
	}
	h.limiters[providerName] = rate.NewLimiter(rate.Limit(rps), burst)
}

// Wait blocks until a token is available for providerName or ctx is cancelled.
func (h *HostLimiter) Wait(ctx context.Context, providerName string) error {
	h.mu.Lock()
	lim, ok := h.limiters[providerName]
	if !ok {
		lim = rate.NewLimiter(rate.Limit(3), 3)
		h.limiters[providerName] = lim
	}
	h.mu.Unlock()
	return lim.Wait(ctx)
}
