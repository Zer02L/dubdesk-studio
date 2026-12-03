package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// SearchResponse aggregates items across providers together with per-provider health diagnostics.
type SearchResponse struct {
	Items    []CatalogItem    `json:"items"`
	Statuses []ProviderStatus `json:"statuses"`
}

// SubtitlesResponse aggregates subtitle tracks across providers.
type SubtitlesResponse struct {
	Tracks   []SubtitleTrack  `json:"tracks"`
	Statuses []ProviderStatus `json:"statuses"`
}

// Service fans out queries across isolated CatalogProviders with per-host rate limits,
// per-provider timeouts (5s default), and persistent SQLite TTL caching.
type Service struct {
	providers []CatalogProvider
	limiter   *HostLimiter
	cache     *Cache
	timeout   time.Duration
	cacheTTL  time.Duration
}

// NewService constructs a resilient catalog aggregator service.
func NewService(cache *Cache, limiter *HostLimiter, providers ...CatalogProvider) *Service {
	if limiter == nil {
		limiter = NewHostLimiter()
	}
	return &Service{
		providers: providers,
		limiter:   limiter,
		cache:     cache,
		timeout:   5 * time.Second,
		cacheTTL:  15 * time.Minute,
	}
}

// RegisterProvider appends an additional provider (such as an external JSON manifest provider).
func (s *Service) RegisterProvider(p CatalogProvider) {
	if p != nil {
		s.providers = append(s.providers, p)
	}
}

// Search queries matching providers concurrently; a failing or slow provider never aborts others.
func (s *Service) Search(ctx context.Context, q SearchQuery) SearchResponse {
	if q.Limit <= 0 {
		q.Limit = 12
	}
	if q.Type == "" {
		q.Type = "all"
	}

	type provResult struct {
		idx    int
		items  []CatalogItem
		status ProviderStatus
	}

	results := make([]provResult, len(s.providers))
	var wg sync.WaitGroup

	for i, p := range s.providers {
		wg.Add(1)
		go func(idx int, prov CatalogProvider) {
			defer wg.Done()
			started := time.Now()
			cacheKey := fmt.Sprintf("search:%s:%s:%s:%d", prov.Name(), strings.ToLower(strings.TrimSpace(q.Query)), q.Type, q.Limit)
			var cached []CatalogItem
			if s.cache != nil && s.cache.Get(ctx, cacheKey, &cached) {
				results[idx] = provResult{
					idx:   idx,
					items: cached,
					status: ProviderStatus{
						Provider:  prov.Name(),
						OK:        true,
						Cached:    true,
						LatencyMs: time.Since(started).Milliseconds(),
						Count:     len(cached),
					},
				}
				return
			}

			pctx, cancel := context.WithTimeout(ctx, s.timeout)
			defer cancel()

			if err := s.limiter.Wait(pctx, prov.Name()); err != nil {
				results[idx] = provResult{
					idx: idx,
					status: ProviderStatus{
						Provider:  prov.Name(),
						OK:        false,
						LatencyMs: time.Since(started).Milliseconds(),
						Error:     err.Error(),
					},
				}
				return
			}

			items, err := prov.Search(pctx, q)
			if err != nil {
				results[idx] = provResult{
					idx: idx,
					status: ProviderStatus{
						Provider:  prov.Name(),
						OK:        false,
						LatencyMs: time.Since(started).Milliseconds(),
						Error:     err.Error(),
					},
				}
				return
			}

			if s.cache != nil && len(items) > 0 {
				s.cache.Set(ctx, cacheKey, prov.Name(), items, s.cacheTTL)
			}
			results[idx] = provResult{
				idx:   idx,
				items: items,
				status: ProviderStatus{
					Provider:  prov.Name(),
					OK:        true,
					LatencyMs: time.Since(started).Milliseconds(),
					Count:     len(items),
				},
			}
		}(i, p)
	}
	wg.Wait()

	resp := SearchResponse{
		Items:    make([]CatalogItem, 0),
		Statuses: make([]ProviderStatus, 0, len(results)),
	}
	for _, r := range results {
		resp.Statuses = append(resp.Statuses, r.status)
		resp.Items = append(resp.Items, r.items...)
	}
	return resp
}

// Details fetches full details/cast/episodes from a named provider.
func (s *Service) Details(ctx context.Context, providerName, externalID string) (*CatalogDetails, error) {
	prov := s.findProvider(providerName)
	if prov == nil {
		return nil, fmt.Errorf("catalog: unknown provider %q", providerName)
	}

	cacheKey := fmt.Sprintf("details:%s:%s", prov.Name(), externalID)
	var cached CatalogDetails
	if s.cache != nil && s.cache.Get(ctx, cacheKey, &cached) {
		return &cached, nil
	}

	pctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	if err := s.limiter.Wait(pctx, prov.Name()); err != nil {
		return nil, err
	}

	details, err := prov.Details(pctx, externalID)
	if err != nil {
		return nil, err
	}
	if s.cache != nil && details != nil {
		s.cache.Set(ctx, cacheKey, prov.Name(), details, s.cacheTTL)
	}
	return details, nil
}

// Subtitles fans out subtitle searches across all providers supporting subtitles.
func (s *Service) Subtitles(ctx context.Context, q SubtitleQuery) SubtitlesResponse {
	type subRes struct {
		tracks []SubtitleTrack
		status ProviderStatus
	}

	results := make([]subRes, len(s.providers))
	var wg sync.WaitGroup
	for i, p := range s.providers {
		wg.Add(1)
		go func(idx int, prov CatalogProvider) {
			defer wg.Done()
			started := time.Now()
			cacheKey := fmt.Sprintf("subs:%s:%s:%s:%d:%d:%d", prov.Name(), strings.ToLower(q.Title), q.IMDbID, q.MALID, q.Season, q.Episode)
			var cached []SubtitleTrack
			if s.cache != nil && s.cache.Get(ctx, cacheKey, &cached) {
				results[idx] = subRes{
					tracks: cached,
					status: ProviderStatus{
						Provider:  prov.Name(),
						OK:        true,
						Cached:    true,
						LatencyMs: time.Since(started).Milliseconds(),
						Count:     len(cached),
					},
				}
				return
			}

			pctx, cancel := context.WithTimeout(ctx, s.timeout)
			defer cancel()
			if err := s.limiter.Wait(pctx, prov.Name()); err != nil {
				results[idx] = subRes{
					status: ProviderStatus{Provider: prov.Name(), OK: false, LatencyMs: time.Since(started).Milliseconds(), Error: err.Error()},
				}
				return
			}

			tracks, err := prov.Subtitles(pctx, q)
			if err != nil {
				results[idx] = subRes{
					status: ProviderStatus{Provider: prov.Name(), OK: false, LatencyMs: time.Since(started).Milliseconds(), Error: err.Error()},
				}
				return
			}
			if s.cache != nil && len(tracks) > 0 {
				s.cache.Set(ctx, cacheKey, prov.Name(), tracks, s.cacheTTL)
			}
			results[idx] = subRes{
				tracks: tracks,
				status: ProviderStatus{
					Provider:  prov.Name(),
					OK:        true,
					LatencyMs: time.Since(started).Milliseconds(),
					Count:     len(tracks),
				},
			}
		}(i, p)
	}
	wg.Wait()

	resp := SubtitlesResponse{
		Tracks:   make([]SubtitleTrack, 0),
		Statuses: make([]ProviderStatus, 0, len(results)),
	}
	for _, r := range results {
		resp.Statuses = append(resp.Statuses, r.status)
		resp.Tracks = append(resp.Tracks, r.tracks...)
	}
	return resp
}

func (s *Service) findProvider(name string) CatalogProvider {
	for _, p := range s.providers {
		if strings.EqualFold(p.Name(), name) {
			return p
		}
	}
	return nil
}

// ErrNotSupported indicates a provider does not implement an optional operation.
var ErrNotSupported = errors.New("catalog: operation not supported by provider")
