package providers

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

type hostRule struct {
	rps           float64
	burst         int
	maxConcurrent int
}

var strictHostRules = map[string]hostRule{
	"api.jikan.moe":          {rps: 1.5, burst: 2, maxConcurrent: 2},
	"shikimori.io":           {rps: 4.0, burst: 4, maxConcurrent: 4},
	"shikimori.one":          {rps: 2.5, burst: 2, maxConcurrent: 2},
	"graphql.anilist.co":     {rps: 2.0, burst: 2, maxConcurrent: 2},
	"ru.yummyani.me":         {rps: 3.0, burst: 4, maxConcurrent: 4},
	"yummyani.me":            {rps: 3.0, burst: 4, maxConcurrent: 4},
	"old.yummyani.me":        {rps: 3.0, burst: 2, maxConcurrent: 2},
	"api.yani.tv":            {rps: 3.0, burst: 4, maxConcurrent: 4},
	"yummyanime.tv":          {rps: 3.0, burst: 4, maxConcurrent: 4},
	"kodikplayer.com":        {rps: 3.0, burst: 4, maxConcurrent: 4},
	"jutsu.tv":               {rps: 2.5, burst: 2, maxConcurrent: 2},
	"nyaa.si":                {rps: 2.0, burst: 2, maxConcurrent: 2},
	"smotret-anime.ru":       {rps: 3.0, burst: 2, maxConcurrent: 2},
	"smotret-anime.com":      {rps: 3.0, burst: 2, maxConcurrent: 2},
	"smotret-anime.co":       {rps: 3.0, burst: 2, maxConcurrent: 2},
	"anime-365.ru":           {rps: 3.0, burst: 2, maxConcurrent: 2},
	"opensubtitles.org":      {rps: 2.5, burst: 2, maxConcurrent: 2},
	"rest.opensubtitles.org": {rps: 2.5, burst: 2, maxConcurrent: 2},
	"subs5.strem.io":         {rps: 4.0, burst: 4, maxConcurrent: 4},
	"subf2m.co":              {rps: 2.5, burst: 2, maxConcurrent: 2},
	"yifysubtitles.ch":       {rps: 2.5, burst: 2, maxConcurrent: 2},
}

var defaultExternalHostRule = hostRule{rps: 4.0, burst: 3, maxConcurrent: 3}

type hostGuardEntry struct {
	limiter *rate.Limiter
	sem     chan struct{}

	mu              sync.Mutex
	blockedUntil    time.Time
	consecutive429s int
}

// HostRateGuard enforces per-host request pacing, concurrency caps, and 429/503 cooldowns
// to protect external providers and CDNs from overload or IP bans.
type HostRateGuard struct {
	mu      sync.Mutex
	entries map[string]*hostGuardEntry
}

var defaultHostRateGuard = NewHostRateGuard()

// NewHostRateGuard creates a new per-host anti-ban rate guard.
func NewHostRateGuard() *HostRateGuard {
	return &HostRateGuard{
		entries: make(map[string]*hostGuardEntry),
	}
}

func normalizeGuardHost(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	return host
}

func isLocalOrLoopbackHost(host string) bool {
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
	}
	return false
}

func ruleForHost(host string) hostRule {
	if r, ok := strictHostRules[host]; ok {
		return r
	}
	for pattern, r := range strictHostRules {
		if strings.HasSuffix(host, "."+pattern) {
			return r
		}
	}
	return defaultExternalHostRule
}

func (g *HostRateGuard) entryFor(host string) *hostGuardEntry {
	g.mu.Lock()
	defer g.mu.Unlock()
	if e, ok := g.entries[host]; ok {
		return e
	}
	rule := ruleForHost(host)
	e := &hostGuardEntry{
		limiter: rate.NewLimiter(rate.Limit(rule.rps), rule.burst),
		sem:     make(chan struct{}, rule.maxConcurrent),
	}
	g.entries[host] = e
	return e
}

// Acquire waits for per-host cooldown, rate-limit token, and concurrency slot.
// The returned release function must be called with the HTTP status code and response headers.
func (g *HostRateGuard) Acquire(ctx context.Context, rawURL string) (func(statusCode int, hdr http.Header), error) {
	host := normalizeGuardHost(rawURL)
	if isLocalOrLoopbackHost(host) {
		return func(int, http.Header) {}, nil
	}

	e := g.entryFor(host)

	e.mu.Lock()
	blockedUntil := e.blockedUntil
	e.mu.Unlock()

	if now := time.Now(); now.Before(blockedUntil) {
		wait := blockedUntil.Sub(now)
		if wait > 3*time.Second {
			return nil, fmt.Errorf("host %s rate-limited (cooldown %s)", host, wait.Round(time.Second))
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}

	if err := e.limiter.Wait(ctx); err != nil {
		return nil, err
	}

	select {
	case e.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	var once sync.Once
	return func(statusCode int, hdr http.Header) {
		once.Do(func() {
			<-e.sem
			e.recordOutcome(statusCode, hdr)
		})
	}, nil
}

func (e *hostGuardEntry) recordOutcome(statusCode int, hdr http.Header) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if statusCode == http.StatusTooManyRequests || statusCode == http.StatusServiceUnavailable {
		e.consecutive429s++
		cooldown := parseRetryAfter(hdr)
		if cooldown <= 0 {
			shift := min(e.consecutive429s-1, 3)
			cooldown = time.Duration(4<<shift) * time.Second
		}
		if cooldown > 30*time.Second {
			cooldown = 30 * time.Second
		}
		until := time.Now().Add(cooldown)
		if until.After(e.blockedUntil) {
			e.blockedUntil = until
		}
		return
	}
	if statusCode >= 200 && statusCode < 400 {
		e.consecutive429s = 0
		e.blockedUntil = time.Time{}
	}
}

func parseRetryAfter(hdr http.Header) time.Duration {
	if hdr == nil {
		return 0
	}
	raw := strings.TrimSpace(hdr.Get("Retry-After"))
	if raw == "" {
		return 0
	}
	if secs, err := strconv.Atoi(raw); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	return 0
}

// AcquireHostRequest enforces the shared per-host anti-ban rate guard for external HTTP requests.
func AcquireHostRequest(ctx context.Context, rawURL string) (func(statusCode int, hdr http.Header), error) {
	return defaultHostRateGuard.Acquire(ctx, rawURL)
}
