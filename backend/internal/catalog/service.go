package catalog

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	reRuFansubGroup  = regexp.MustCompile(`(?i)anilibria|crunchyroll|subsplease|erai|horrible|animedia|studioband|wakanim|netflix|kazoku|anirise|medusa|sovetromantica`)
	reCrunchyrollSub = regexp.MustCompile(`(?i)crunchyroll|subsplease|erai|horrible`)
)

// SubtitleCandidateScore ranks a subtitle candidate by provider reputation and
// format before its content is downloaded. It is shared by the aggregate list
// endpoint and the best-subtitle auto-import so both show quality first.
func SubtitleCandidateScore(tr SubtitleTrack) float64 {
	score := 24.0
	switch strings.ToUpper(strings.TrimSpace(tr.Format)) {
	case "ASS", "SSA":
		score += 18
	case "VTT":
		score += 6
	}
	lowerSource := strings.ToLower(tr.Source)
	switch {
	case strings.Contains(lowerSource, "anime365"):
		score += 36
	case strings.Contains(lowerSource, "animetosho"):
		score += 26
	case strings.Contains(lowerSource, "subdl"):
		score += 24
	case strings.Contains(lowerSource, "subf2m"):
		score += 18
	case strings.Contains(lowerSource, "yifysubtitles"):
		score += 16
	case strings.Contains(lowerSource, "opensubtitles"):
		score += 12
	case strings.Contains(lowerSource, "anisub"):
		score += 14
	case strings.Contains(lowerSource, "subtitlecat"):
		score += 4
	}
	lowerMeta := strings.ToLower(tr.Filename + " " + tr.Source)
	switch {
	case strings.Contains(lowerMeta, "crunchyroll"):
		score += 32
	case reCrunchyrollSub.MatchString(tr.Filename) || reCrunchyrollSub.MatchString(tr.Source):
		score += 24
	case reRuFansubGroup.MatchString(tr.Filename):
		score += 10
	}
	if tr.Downloads > 0 {
		score += min(16, math.Log10(float64(tr.Downloads)+1)*6)
	}
	return min(100, score)
}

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
	providers        []CatalogProvider
	limiter          *HostLimiter
	cache            *Cache
	timeout          time.Duration
	cacheTTL         time.Duration
	videoDiscoverer  VideoDiscoverer
	audioDiscoverer  AudioDiscoverer
	charSearcher     CharacterSearcher
	detailsEnricher  DetailsEnricher
	bestSubsFetcher  BestSubtitlesFetcher
	subExtraSearcher SubtitleExtraSearcher
	seasonalRec      SeasonalRecommender

	searchMu       sync.Mutex
	searchMem      map[string]cachedSearchEntry
	searchInFlight map[string]*searchCall

	detailsSF *ttlSingleflight[*CatalogDetails]
	subsSF    *ttlSingleflight[SubtitlesResponse]
	videosSF  *ttlSingleflight[VideosResponse]
	charsSF   *ttlSingleflight[CharacterSearchResponse]
	recSF     *ttlSingleflight[RecommendationsResponse]
}

type cachedSearchEntry struct {
	resp      SearchResponse
	expiresAt time.Time
}

type searchCall struct {
	done chan struct{}
	resp SearchResponse
}

// NewService constructs a resilient catalog aggregator service.
func NewService(cache *Cache, limiter *HostLimiter, providers ...CatalogProvider) *Service {
	if limiter == nil {
		limiter = NewHostLimiter()
	}
	return &Service{
		providers:      providers,
		limiter:        limiter,
		cache:          cache,
		timeout:        5 * time.Second,
		cacheTTL:       15 * time.Minute,
		searchMem:      make(map[string]cachedSearchEntry),
		searchInFlight: make(map[string]*searchCall),
		detailsSF:      newTTLSingleflight[*CatalogDetails](128),
		subsSF:         newTTLSingleflight[SubtitlesResponse](128),
		videosSF:       newTTLSingleflight[VideosResponse](128),
		charsSF:        newTTLSingleflight[CharacterSearchResponse](128),
		recSF:          newTTLSingleflight[RecommendationsResponse](16),
	}
}

// RegisterProvider appends an additional provider (such as an external JSON manifest provider).
func (s *Service) RegisterProvider(p CatalogProvider) {
	if p != nil {
		s.providers = append(s.providers, p)
	}
}

func (s *Service) SetVideoDiscoverer(v VideoDiscoverer)           { s.videoDiscoverer = v }
func (s *Service) SetAudioDiscoverer(a AudioDiscoverer)           { s.audioDiscoverer = a }
func (s *Service) SetCharacterSearcher(c CharacterSearcher)       { s.charSearcher = c }
func (s *Service) SetDetailsEnricher(d DetailsEnricher)           { s.detailsEnricher = d }
func (s *Service) SetBestSubtitlesFetcher(b BestSubtitlesFetcher) { s.bestSubsFetcher = b }
func (s *Service) SetSubtitleExtraSearcher(x SubtitleExtraSearcher) {
	s.subExtraSearcher = x
}
func (s *Service) SetSeasonalRecommender(r SeasonalRecommender) { s.seasonalRec = r }

func cloneSearchResponseCached(resp SearchResponse) SearchResponse {
	items := make([]CatalogItem, len(resp.Items))
	copy(items, resp.Items)
	statuses := make([]ProviderStatus, len(resp.Statuses))
	for i, st := range resp.Statuses {
		if st.OK && st.Count > 0 {
			st.Cached = true
		}
		statuses[i] = st
	}
	return SearchResponse{Items: items, Statuses: statuses}
}

// Search queries matching providers concurrently; a failing or slow provider never aborts others.
func (s *Service) Search(ctx context.Context, q SearchQuery) SearchResponse {
	if q.Limit <= 0 {
		q.Limit = 12
	}
	if q.Type == "" {
		q.Type = "all"
	}

	normQuery := strings.ToLower(strings.TrimSpace(q.Query))
	cacheType := q.Type
	if normQuery == "" && cacheType == "all" {
		cacheType = "anime"
	}
	memKey := fmt.Sprintf("v2:%s:%s:%d", normQuery, cacheType, q.Limit)

	var call *searchCall
	if s.cache != nil {
		s.searchMu.Lock()
		if entry, ok := s.searchMem[memKey]; ok && time.Now().Before(entry.expiresAt) {
			s.searchMu.Unlock()
			return cloneSearchResponseCached(entry.resp)
		}
		if inflight, ok := s.searchInFlight[memKey]; ok {
			s.searchMu.Unlock()
			select {
			case <-inflight.done:
				return cloneSearchResponseCached(inflight.resp)
			case <-ctx.Done():
				return SearchResponse{Items: []CatalogItem{}, Statuses: []ProviderStatus{}}
			}
		}
		call = &searchCall{done: make(chan struct{})}
		s.searchInFlight[memKey] = call
		s.searchMu.Unlock()
	}

	type provResult struct {
		idx    int
		items  []CatalogItem
		status ProviderStatus
	}

	results := make([]provResult, len(s.providers))
	var wg sync.WaitGroup

	fanoutCtx, cancelFanout := context.WithCancel(ctx)
	defer cancelFanout()
	var (
		graceOnce  sync.Once
		graceMu    sync.Mutex
		graceTimer *time.Timer
	)
	triggerGrace := func() {
		graceOnce.Do(func() {
			graceMu.Lock()
			graceTimer = time.AfterFunc(1800*time.Millisecond, cancelFanout)
			graceMu.Unlock()
		})
	}

	ttl := s.cacheTTL
	if normQuery == "" && ttl < time.Hour {
		ttl = time.Hour
	}

	for i, p := range s.providers {
		if sf, ok := p.(SearchFilter); ok && !sf.CanSearch(q) {
			results[i] = provResult{
				idx: i,
				status: ProviderStatus{
					Provider: p.Name(),
					OK:       true,
					Count:    0,
				},
			}
			continue
		}

		wg.Add(1)
		go func(idx int, prov CatalogProvider) {
			defer wg.Done()
			started := time.Now()
			cacheKey := fmt.Sprintf("search:v2:%s:%s:%s:%d", prov.Name(), normQuery, cacheType, q.Limit)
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
				if len(cached) > 0 {
					triggerGrace()
				}
				return
			}

			pctx, cancel := context.WithTimeout(fanoutCtx, s.timeout)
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
				s.cache.Set(ctx, cacheKey, prov.Name(), items, ttl)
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
			if len(items) > 0 {
				triggerGrace()
			}
		}(i, p)
	}
	wg.Wait()
	graceMu.Lock()
	if graceTimer != nil {
		graceTimer.Stop()
	}
	graceMu.Unlock()

	resp := SearchResponse{
		Items:    make([]CatalogItem, 0),
		Statuses: make([]ProviderStatus, 0, len(results)),
	}
	for _, r := range results {
		resp.Statuses = append(resp.Statuses, r.status)
		resp.Items = append(resp.Items, r.items...)
	}
	resp.Items = DedupeAndRankCatalogItems(q.Query, resp.Items)
	if q.Limit > 0 && len(resp.Items) > q.Limit {
		resp.Items = resp.Items[:q.Limit]
	}

	if call != nil {
		s.searchMu.Lock()
		if len(resp.Items) > 0 {
			if len(s.searchMem) >= 64 {
				clear(s.searchMem)
			}
			s.searchMem[memKey] = cachedSearchEntry{
				resp:      resp,
				expiresAt: time.Now().Add(min(ttl, 5*time.Minute)),
			}
		}
		delete(s.searchInFlight, memKey)
		call.resp = resp
		close(call.done)
		s.searchMu.Unlock()
	}

	return resp
}

// Details fetches full details/cast/episodes from a named provider.
func (s *Service) Details(ctx context.Context, providerName, externalID string) (*CatalogDetails, error) {
	prov := s.findProvider(providerName)
	if prov == nil {
		return nil, fmt.Errorf("catalog: unknown provider %q", providerName)
	}

	cacheKey := fmt.Sprintf("details:v4:%s:%s", prov.Name(), externalID)
	det, _, err := s.detailsSF.Do(
		ctx,
		cacheKey,
		s.cache != nil,
		min(s.cacheTTL, 10*time.Minute),
		func(d *CatalogDetails) bool { return d != nil && len(d.Characters) > 0 },
		func(fctx context.Context) (*CatalogDetails, error) {
			var cached CatalogDetails
			if s.cache != nil && s.cache.Get(fctx, cacheKey, &cached) {
				return &cached, nil
			}

			pctx, cancel := context.WithTimeout(fctx, 7*time.Second)
			defer cancel()
			if err := s.limiter.Wait(pctx, prov.Name()); err != nil {
				return nil, err
			}

			details, err := prov.Details(pctx, externalID)
			if err != nil {
				return nil, err
			}
			if s.detailsEnricher != nil && details != nil {
				ectx, ecancel := context.WithTimeout(fctx, 10*time.Second)
				if enriched, eerr := s.detailsEnricher.EnrichDetails(ectx, prov.Name(), externalID, details); eerr == nil && enriched != nil {
					details = enriched
				}
				ecancel()
			}
			if s.cache != nil && details != nil && len(details.Characters) > 0 {
				s.cache.Set(fctx, cacheKey, prov.Name(), details, s.cacheTTL)
			}
			return details, nil
		},
	)
	return det, err
}

func cloneSubtitlesResponseCached(resp SubtitlesResponse) SubtitlesResponse {
	tracks := make([]SubtitleTrack, len(resp.Tracks))
	copy(tracks, resp.Tracks)
	statuses := make([]ProviderStatus, len(resp.Statuses))
	for i, st := range resp.Statuses {
		if st.OK && st.Count > 0 {
			st.Cached = true
		}
		statuses[i] = st
	}
	return SubtitlesResponse{Tracks: tracks, Statuses: statuses}
}

// Subtitles fans out subtitle searches across all providers supporting subtitles.
func (s *Service) Subtitles(ctx context.Context, q SubtitleQuery) SubtitlesResponse {
	aggKey := fmt.Sprintf("subs:v6:%s:%s:%s:%s:%d:%d:%d",
		strings.ToLower(strings.TrimSpace(q.Title)),
		strings.ToLower(strings.TrimSpace(q.TitleEn)),
		q.IMDbID, q.Type, q.MALID, q.Season, q.Episode,
	)
	resp, cachedHit, err := s.subsSF.Do(
		ctx,
		aggKey,
		s.cache != nil,
		10*time.Minute,
		func(r SubtitlesResponse) bool { return len(r.Tracks) > 0 },
		func(fctx context.Context) (SubtitlesResponse, error) {
			var cachedAgg SubtitlesResponse
			if s.cache != nil && s.cache.Get(fctx, aggKey, &cachedAgg) && len(cachedAgg.Tracks) > 0 {
				return cloneSubtitlesResponseCached(cachedAgg), nil
			}

			type subRes struct {
				tracks []SubtitleTrack
				status ProviderStatus
			}

			var extraTracks []SubtitleTrack
			var extraStatuses []ProviderStatus
			var wgExtra sync.WaitGroup
			if s.subExtraSearcher != nil {
				wgExtra.Add(1)
				go func() {
					defer wgExtra.Done()
					ectx, ecancel := context.WithTimeout(fctx, 9*time.Second)
					defer ecancel()
					extraTracks, extraStatuses = s.subExtraSearcher.SearchExtraSubtitles(ectx, q)
				}()
			}

			results := make([]subRes, len(s.providers))
			var wg sync.WaitGroup
			for i, p := range s.providers {
				// SearchExtraSubtitles already queries OpenSubtitles Stremio v3 + REST.
				if s.subExtraSearcher != nil && strings.EqualFold(p.Name(), "opensubtitles") {
					results[i] = subRes{
						status: ProviderStatus{Provider: p.Name(), OK: true, Count: 0},
					}
					continue
				}
				wg.Add(1)
				go func(idx int, prov CatalogProvider) {
					defer wg.Done()
					started := time.Now()
					cacheKey := fmt.Sprintf("subs:v4:%s:%s:%s:%s:%s:%d:%d:%d", prov.Name(), strings.ToLower(q.Title), strings.ToLower(q.TitleEn), q.IMDbID, q.Type, q.MALID, q.Season, q.Episode)
					var cached []SubtitleTrack
					if s.cache != nil && s.cache.Get(fctx, cacheKey, &cached) {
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

					pctx, cancel := context.WithTimeout(fctx, s.timeout)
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
						s.cache.Set(fctx, cacheKey, prov.Name(), tracks, s.cacheTTL)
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
			wgExtra.Wait()

			out := SubtitlesResponse{
				Tracks:   make([]SubtitleTrack, 0),
				Statuses: make([]ProviderStatus, 0, len(results)+len(extraStatuses)),
			}
			seenURLs := make(map[string]struct{})
			for _, r := range results {
				out.Statuses = append(out.Statuses, r.status)
				for _, t := range r.tracks {
					if t.URL == "" {
						continue
					}
					if _, ok := seenURLs[t.URL]; ok {
						continue
					}
					seenURLs[t.URL] = struct{}{}
					out.Tracks = append(out.Tracks, t)
				}
			}
			out.Statuses = append(out.Statuses, extraStatuses...)
			for _, t := range extraTracks {
				if t.URL == "" {
					continue
				}
				if _, ok := seenURLs[t.URL]; ok {
					continue
				}
				seenURLs[t.URL] = struct{}{}
				out.Tracks = append(out.Tracks, t)
			}
			subLangRank := func(lang string) int {
				switch strings.ToLower(lang) {
				case "ru":
					return 0
				case "en":
					return 1
				default:
					return 2
				}
			}
			sort.SliceStable(out.Tracks, func(i, j int) bool {
				li, lj := subLangRank(out.Tracks[i].Lang), subLangRank(out.Tracks[j].Lang)
				if li != lj {
					return li < lj
				}
				return SubtitleCandidateScore(out.Tracks[i]) > SubtitleCandidateScore(out.Tracks[j])
			})
			if s.cache != nil && len(out.Tracks) > 0 {
				s.cache.Set(fctx, aggKey, "subtitles", out, s.cacheTTL)
			}
			return out, nil
		},
	)
	if err != nil {
		return SubtitlesResponse{Tracks: []SubtitleTrack{}, Statuses: []ProviderStatus{}}
	}
	if cachedHit {
		return cloneSubtitlesResponseCached(resp)
	}
	return resp
}

// SearchVideos fans out concurrent video source discovery across configured online providers.
func (s *Service) SearchVideos(ctx context.Context, q VideoQuery) VideosResponse {
	if s.videoDiscoverer == nil {
		return VideosResponse{Sources: []OnlineVideoSource{}, Statuses: []ProviderStatus{}}
	}
	if q.Type != "movie" {
		if q.Season <= 0 {
			q.Season = 1
		}
		if q.Episode <= 0 {
			q.Episode = 1
		}
	}
	cacheKey := fmt.Sprintf("videos:v10:%s:%s:%s:%s:%s:%s:%s:%d:%d:%d:%d:%v",
		strings.ToLower(strings.TrimSpace(q.Title)),
		strings.ToLower(strings.TrimSpace(q.TitleEn)),
		strings.ToLower(strings.TrimSpace(q.TitleRu)),
		strings.ToLower(strings.TrimSpace(q.TitleRomaji)),
		strings.ToLower(strings.TrimSpace(q.TitleJa)),
		q.IMDbID, q.Type, q.MALID, q.AniLibriaID, q.Season, q.Episode, q.OriginalOnly,
	)
	resp, _, err := s.videosSF.Do(
		ctx,
		cacheKey,
		s.cache != nil,
		10*time.Minute,
		func(r VideosResponse) bool { return len(r.Sources) > 0 },
		func(fctx context.Context) (VideosResponse, error) {
			var cached VideosResponse
			if s.cache != nil && s.cache.Get(fctx, cacheKey, &cached) {
				return cached, nil
			}
			vctx, cancel := context.WithTimeout(fctx, 12*time.Second)
			defer cancel()
			sources, statuses, verr := s.videoDiscoverer.SearchVideos(vctx, q)
			if verr != nil {
				return VideosResponse{
					Sources: []OnlineVideoSource{},
					Statuses: []ProviderStatus{{
						Provider: "video_discovery",
						OK:       false,
						Error:    verr.Error(),
					}},
				}, nil
			}
			if sources == nil {
				sources = []OnlineVideoSource{}
			}
			if statuses == nil {
				statuses = []ProviderStatus{}
			}
			out := VideosResponse{Sources: sources, Statuses: statuses}
			if s.cache != nil && len(sources) > 0 {
				s.cache.Set(fctx, cacheKey, "videos", out, 10*time.Minute)
			}
			return out, nil
		},
	)
	if err != nil {
		return VideosResponse{Sources: []OnlineVideoSource{}, Statuses: []ProviderStatus{}}
	}
	return resp
}

// SearchAudio searches online original/dubbed audio stems and video-derived tracks.
func (s *Service) SearchAudio(ctx context.Context, q AudioQuery) AudioTracksResponse {
	if s.audioDiscoverer == nil {
		return AudioTracksResponse{Tracks: []OnlineAudioTrack{}, Statuses: []ProviderStatus{}}
	}
	if q.Season <= 0 {
		q.Season = 1
	}
	if q.Episode <= 0 {
		q.Episode = 1
	}
	cacheKey := fmt.Sprintf("audio:v3:%s:%s:%s:%d:%d:%d:%d",
		strings.ToLower(strings.TrimSpace(q.Title)),
		strings.ToLower(strings.TrimSpace(q.TitleEn)),
		strings.ToLower(strings.TrimSpace(q.TitleRu)),
		q.MALID, q.AniLibriaID, q.Season, q.Episode,
	)
	var cached AudioTracksResponse
	if s.cache != nil && s.cache.Get(ctx, cacheKey, &cached) {
		return cached
	}
	actx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	tracks, statuses, err := s.audioDiscoverer.SearchAudio(actx, q)
	if err != nil {
		return AudioTracksResponse{
			Tracks: []OnlineAudioTrack{},
			Statuses: []ProviderStatus{{
				Provider: "audio_discovery",
				OK:       false,
				Error:    err.Error(),
			}},
		}
	}
	if tracks == nil {
		tracks = []OnlineAudioTrack{}
	}
	if statuses == nil {
		statuses = []ProviderStatus{}
	}
	resp := AudioTracksResponse{Tracks: tracks, Statuses: statuses}
	if s.cache != nil && len(tracks) > 0 {
		s.cache.Set(ctx, cacheKey, "audio", resp, 10*time.Minute)
	}
	return resp
}

// SearchCharacters searches AniDB / AniList / Shikimori character cast metadata.
func (s *Service) SearchCharacters(ctx context.Context, q CharacterSearchQuery) CharacterSearchResponse {
	if s.charSearcher == nil {
		return CharacterSearchResponse{Characters: []CharacterSearchResult{}, Source: "disabled"}
	}
	cacheKey := fmt.Sprintf("chars:v9:%s:%d:%d:%s:%d:%d:%s:%s:%v",
		strings.ToLower(strings.TrimSpace(q.Query)),
		q.MALID, q.AniDBID,
		q.IMDbID, q.Season, q.Episode, q.Type,
		strings.ToLower(strings.TrimSpace(q.Title)),
		q.SkipFanArt,
	)
	resp, _, err := s.charsSF.Do(
		ctx,
		cacheKey,
		s.cache != nil,
		15*time.Minute,
		func(r CharacterSearchResponse) bool { return len(r.Characters) > 0 },
		func(fctx context.Context) (CharacterSearchResponse, error) {
			var cached CharacterSearchResponse
			if s.cache != nil && s.cache.Get(fctx, cacheKey, &cached) {
				return cached, nil
			}
			cctx, cancel := context.WithTimeout(fctx, 10*time.Second)
			defer cancel()
			out, cerr := s.charSearcher.SearchCharacters(cctx, q)
			if cerr != nil || out == nil {
				errMsg := ""
				if cerr != nil {
					errMsg = cerr.Error()
				}
				return CharacterSearchResponse{Characters: []CharacterSearchResult{}, Warning: errMsg}, nil
			}
			if out.Characters == nil {
				out.Characters = []CharacterSearchResult{}
			}
			if s.cache != nil && len(out.Characters) > 0 {
				s.cache.Set(fctx, cacheKey, "characters", *out, 15*time.Minute)
			}
			return *out, nil
		},
	)
	if err != nil {
		return CharacterSearchResponse{Characters: []CharacterSearchResult{}, Warning: err.Error()}
	}
	return resp
}

// Recommendations returns recently completed anime from the previous count broadcast seasons.
func (s *Service) Recommendations(ctx context.Context, seasonsCount, limit int) RecommendationsResponse {
	if seasonsCount <= 0 {
		seasonsCount = 3
	}
	if seasonsCount > 4 {
		seasonsCount = 4
	}
	if limit <= 0 {
		limit = 24
	}
	if limit > 40 {
		limit = 40
	}

	windows := RecentCompletedAnimeSeasons(time.Now().UTC(), seasonsCount)
	if s.seasonalRec == nil {
		return RecommendationsResponse{
			Seasons: windows,
			Items:   []CatalogItem{},
			Status: ProviderStatus{
				Provider: "recommendations",
				OK:       true,
				Count:    0,
			},
		}
	}

	keys := make([]string, len(windows))
	for i, w := range windows {
		keys[i] = w.Key
	}
	cacheKey := fmt.Sprintf("rec:v1:%s:%d", strings.Join(keys, ","), limit)

	cloneCached := func(resp RecommendationsResponse) RecommendationsResponse {
		items := make([]CatalogItem, len(resp.Items))
		copy(items, resp.Items)
		seasons := make([]SeasonWindow, len(resp.Seasons))
		copy(seasons, resp.Seasons)
		st := resp.Status
		if st.OK && len(items) > 0 {
			st.Cached = true
		}
		return RecommendationsResponse{Seasons: seasons, Items: items, Status: st}
	}

	resp, cachedHit, err := s.recSF.Do(
		ctx,
		cacheKey,
		s.cache != nil,
		15*time.Minute,
		func(r RecommendationsResponse) bool { return len(r.Items) > 0 },
		func(fctx context.Context) (RecommendationsResponse, error) {
			started := time.Now()
			var cached RecommendationsResponse
			if s.cache != nil && s.cache.Get(fctx, cacheKey, &cached) && len(cached.Items) > 0 {
				cached.Status.Cached = true
				cached.Status.LatencyMs = time.Since(started).Milliseconds()
				if cached.Seasons == nil {
					cached.Seasons = windows
				}
				return cloneCached(cached), nil
			}

			rctx, cancel := context.WithTimeout(fctx, 7*time.Second)
			defer cancel()
			items, rerr := s.seasonalRec.RecentCompletedAnime(rctx, windows, limit)
			if rerr != nil {
				return RecommendationsResponse{
					Seasons: windows,
					Items:   []CatalogItem{},
					Status: ProviderStatus{
						Provider:  "recommendations",
						OK:        false,
						LatencyMs: time.Since(started).Milliseconds(),
						Error:     rerr.Error(),
						Count:     0,
					},
				}, nil
			}
			if items == nil {
				items = []CatalogItem{}
			}
			out := RecommendationsResponse{
				Seasons: windows,
				Items:   items,
				Status: ProviderStatus{
					Provider:  "recommendations",
					OK:        true,
					LatencyMs: time.Since(started).Milliseconds(),
					Count:     len(items),
				},
			}
			if s.cache != nil && len(items) > 0 {
				s.cache.Set(fctx, cacheKey, "recommendations", out, 2*time.Hour)
			}
			return out, nil
		},
	)
	if err != nil {
		return RecommendationsResponse{
			Seasons: windows,
			Items:   []CatalogItem{},
			Status: ProviderStatus{
				Provider: "recommendations",
				OK:       false,
				Error:    err.Error(),
			},
		}
	}
	if resp.Seasons == nil {
		resp.Seasons = windows
	}
	if resp.Items == nil {
		resp.Items = []CatalogItem{}
	}
	if cachedHit {
		return cloneCached(resp)
	}
	return resp
}

// FetchBestSubtitles downloads the highest-scoring RU primary and EN secondary subtitle files.
func (s *Service) FetchBestSubtitles(ctx context.Context, q SubtitleQuery) (*BestSubtitlesResult, error) {
	if s.bestSubsFetcher == nil {
		return nil, ErrNotSupported
	}
	bctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return s.bestSubsFetcher.FetchBestSubtitles(bctx, q)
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
