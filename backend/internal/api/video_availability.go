package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog/providers"
)

const (
	videoAvailabilityAvailable   = "available"
	videoAvailabilityUnavailable = "unavailable"
	videoAvailabilityUnknown     = "unknown"
)

var (
	streamCheckHTTPClient = &http.Client{
		Timeout:       3 * time.Second,
		CheckRedirect: validatedMediaCheckRedirect,
	}
	torrServeCheckHTTPClient = &http.Client{
		Timeout: 3 * time.Second,
	}
)

func availabilityOrder(status string) int {
	switch status {
	case videoAvailabilityAvailable:
		return 0
	case videoAvailabilityUnknown, "":
		return 1
	default:
		return 2
	}
}

type cachedVideoAvailability struct {
	status    string
	reason    string
	expiresAt time.Time
}

const (
	videoAvailabilityCacheTTL   = 2 * time.Minute
	videoAvailabilityCacheLimit = 512
)

func (s *Server) getCachedAvailability(streamURL string) (status, reason string, ok bool) {
	if s == nil || streamURL == "" {
		return "", "", false
	}
	s.availMu.Lock()
	defer s.availMu.Unlock()
	entry, exists := s.availCache[streamURL]
	if !exists || !time.Now().Before(entry.expiresAt) {
		return "", "", false
	}
	return entry.status, entry.reason, true
}

func (s *Server) setCachedAvailability(streamURL, status, reason string) {
	if s == nil || streamURL == "" || status == "" || status == videoAvailabilityUnknown {
		return
	}
	s.availMu.Lock()
	defer s.availMu.Unlock()
	if s.availCache == nil {
		s.availCache = make(map[string]cachedVideoAvailability)
	}
	if len(s.availCache) >= videoAvailabilityCacheLimit {
		clear(s.availCache)
	}
	s.availCache[streamURL] = cachedVideoAvailability{
		status:    status,
		reason:    reason,
		expiresAt: time.Now().Add(videoAvailabilityCacheTTL),
	}
}

// checkVideoSourcesAvailability probes each candidate stream concurrently (2.5s budget)
// to populate Availability ("available" | "unavailable" | "unknown") and AvailabilityError,
// then stable-sorts available streams ahead of unknown/unavailable ones.
func (s *Server) checkVideoSourcesAvailability(ctx context.Context, sources []catalog.OnlineVideoSource) []catalog.OnlineVideoSource {
	return s.checkVideoSourcesAvailabilityOpts(ctx, sources, len(sources), 2500*time.Millisecond, false)
}

func (s *Server) checkVideoSourcesAvailabilityOpts(
	ctx context.Context,
	sources []catalog.OnlineVideoSource,
	maxProbes int,
	timeout time.Duration,
	forceRefresh bool,
) []catalog.OnlineVideoSource {
	if len(sources) == 0 {
		return []catalog.OnlineVideoSource{}
	}

	out := make([]catalog.OnlineVideoSource, len(sources))
	copy(out, sources)

	if maxProbes <= 0 {
		maxProbes = len(out)
	}
	if timeout <= 0 {
		timeout = 2500 * time.Millisecond
	}

	toProbe := make([]int, 0, min(len(out), maxProbes))
	for i := range out {
		streamURL := strings.TrimSpace(out[i].StreamURL)
		if !forceRefresh {
			if st, reason, ok := s.getCachedAvailability(streamURL); ok {
				out[i].Availability = st
				out[i].AvailabilityError = reason
				continue
			}
		}
		if len(toProbe) < maxProbes {
			toProbe = append(toProbe, i)
		} else if out[i].Availability == "" {
			out[i].Availability = videoAvailabilityUnknown
		}
	}

	if len(toProbe) > 0 {
		checkCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()

		sem := make(chan struct{}, 8)
		var wg sync.WaitGroup
		for _, idx := range toProbe {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-checkCtx.Done():
					out[i].Availability = videoAvailabilityUnknown
					out[i].AvailabilityError = "Таймаут проверки"
					return
				}
				status, reason := s.probeVideoSourceAvailability(checkCtx, out[i])
				out[i].Availability = status
				out[i].AvailabilityError = reason
				s.setCachedAvailability(strings.TrimSpace(out[i].StreamURL), status, reason)
			}(idx)
		}
		wg.Wait()
	}

	sort.SliceStable(out, func(i, j int) bool {
		return availabilityOrder(out[i].Availability) < availabilityOrder(out[j].Availability)
	})
	return out
}

func (s *Server) probeVideoSourceAvailability(ctx context.Context, src catalog.OnlineVideoSource) (status, reason string) {
	rawURL := strings.TrimSpace(src.StreamURL)
	if rawURL == "" {
		return videoAvailabilityUnavailable, "Пустой URL"
	}
	if src.StreamType == "youtube" {
		return videoAvailabilityUnknown, ""
	}

	if target, isTS, err := s.resolveTorrServeProxyPath(rawURL); isTS {
		if err != nil {
			return videoAvailabilityUnavailable, "TorrServe недоступен"
		}
		return probeHTTPStream(ctx, torrServeCheckHTTPClient, target, "", false, false)
	}

	u, err := validateAllowedMediaURL(rawURL)
	if err != nil {
		return videoAvailabilityUnavailable, "URL не разрешён"
	}

	referer := deriveMediaReferer(u.Hostname())
	if referer == "" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(src.Referer)), "https://") {
		referer = strings.TrimSpace(src.Referer)
	}

	lowerPath := strings.ToLower(u.Path)
	isHLS := strings.HasSuffix(lowerPath, ".m3u8") || src.StreamType == "hls"
	isDASH := strings.HasSuffix(lowerPath, ".mpd")
	return probeHTTPStream(ctx, streamCheckHTTPClient, u.String(), referer, isHLS, isDASH)
}

func probeHTTPStream(ctx context.Context, client *http.Client, targetURL, referer string, isHLS, isDASH bool) (status, reason string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return videoAvailabilityUnavailable, "Некорректный URL"
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	isManifest := isHLS || isDASH
	if !isManifest {
		req.Header.Set("Range", "bytes=0-1023")
	}

	release, err := providers.AcquireHostRequest(ctx, targetURL)
	if err != nil {
		return videoAvailabilityUnknown, "Ограничение запросов"
	}

	resp, err := client.Do(req) //nolint:gosec // targetURL is validated by validateAllowedMediaURL or resolveTorrServeProxyPath
	if err != nil {
		release(0, nil)
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return videoAvailabilityUnknown, "Таймаут проверки"
		}
		var urlErr *url.Error
		if errors.As(err, &urlErr) && urlErr.Timeout() {
			return videoAvailabilityUnknown, "Таймаут проверки"
		}
		return videoAvailabilityUnavailable, "Ошибка соединения"
	}
	release(resp.StatusCode, resp.Header)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusBadRequest {
		return videoAvailabilityUnavailable, fmt.Sprintf("HTTP %d", resp.StatusCode)
	}

	buf, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	trimmed := strings.TrimSpace(string(buf))
	lowerBody := strings.ToLower(trimmed)
	if strings.Contains(ct, "text/html") || strings.HasPrefix(lowerBody, "<!doctype") || strings.HasPrefix(lowerBody, "<html") {
		return videoAvailabilityUnavailable, "HTML вместо потока"
	}

	if isManifest && resp.StatusCode == http.StatusOK {
		if parsed, perr := url.Parse(targetURL); perr == nil {
			lp := strings.ToLower(parsed.Path)
			if strings.HasSuffix(lp, ".m3u8") && !strings.Contains(trimmed, "#EXTM3U") {
				return videoAvailabilityUnavailable, "Некорректный HLS"
			}
			if strings.HasSuffix(lp, ".mpd") && !strings.Contains(trimmed, "<MPD") {
				return videoAvailabilityUnavailable, "Некорректный DASH"
			}
		}
	}

	return videoAvailabilityAvailable, ""
}
