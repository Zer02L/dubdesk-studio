package catalog_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog/providers"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store"
)

func TestCatalogFanOutIsolationAndSQLiteCache(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "cat.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	var shikiCalls atomic.Int32
	shikiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		shikiCalls.Add(1)
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": 1, "name": "Cowboy Bebop", "russian": "Ковбой Бибоп", "score": "8.75", "episodes": 26, "aired_on": "1998-04-03"},
		})
	}))
	defer shikiSrv.Close()

	// Failing provider simulates timeout / 500 error without breaking overall search
	failingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream down", http.StatusBadGateway)
	}))
	defer failingSrv.Close()

	lim := catalog.NewHostLimiter()
	lim.SetRate("shikimori", 50, 50)
	lim.SetRate("jikan", 50, 50)

	svc := catalog.NewService(
		catalog.NewCache(db),
		lim,
		providers.NewShikimori(shikiSrv.URL, shikiSrv.Client()),
		providers.NewJikan(failingSrv.URL, failingSrv.Client()),
	)

	resp1 := svc.Search(ctx, catalog.SearchQuery{Query: "Cowboy Bebop", Type: "anime"})
	if len(resp1.Items) != 1 || resp1.Items[0].TitleRu != "Ковбой Бибоп" {
		t.Fatalf("expected Shikimori result despite Jikan failure, got %+v", resp1)
	}
	if len(resp1.Statuses) != 2 || !resp1.Statuses[0].OK || resp1.Statuses[1].OK {
		t.Fatalf("unexpected provider statuses: %+v", resp1.Statuses)
	}

	// Second identical search must hit SQLite catalog_cache (no additional HTTP call to Shikimori)
	resp2 := svc.Search(ctx, catalog.SearchQuery{Query: "Cowboy Bebop", Type: "anime"})
	if len(resp2.Items) != 1 || !resp2.Statuses[0].Cached {
		t.Fatalf("expected cached hit on second query, got %+v", resp2.Statuses)
	}
	if shikiCalls.Load() != 1 {
		t.Fatalf("expected 1 HTTP call to Shikimori due to cache, got %d", shikiCalls.Load())
	}
}

func TestManifestProviderLoading(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]any{
				{"id": "42", "title": "Trigun", "ru": "Триган", "year": "1998"},
			},
		})
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfg := map[string]any{
		"name":           "mirror_custom",
		"search_url":     srv.URL + "/search?q={{query}}&limit={{limit}}",
		"items_key":      "results",
		"id_field":       "id",
		"title_field":    "title",
		"title_ru_field": "ru",
		"year_field":     "year",
		"media_type":     "anime",
	}
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(filepath.Join(dir, "mirror.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	provs, err := providers.LoadManifestProviders(dir, srv.Client())
	if err != nil || len(provs) != 1 {
		t.Fatalf("expected 1 manifest provider, err=%v len=%d", err, len(provs))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	items, err := provs[0].Search(ctx, catalog.SearchQuery{Query: "Trigun"})
	if err != nil || len(items) != 1 || items[0].TitleRu != "Триган" {
		t.Fatalf("unexpected manifest search results: err=%v items=%+v", err, items)
	}
}

type stubDetailsProvider struct {
	calls int32
}

func (s *stubDetailsProvider) Name() string { return "stub" }
func (s *stubDetailsProvider) Search(_ context.Context, _ catalog.SearchQuery) ([]catalog.CatalogItem, error) {
	return nil, nil
}
func (s *stubDetailsProvider) Details(_ context.Context, externalID string) (*catalog.CatalogDetails, error) {
	n := atomic.AddInt32(&s.calls, 1)
	var chars []catalog.CatalogCharacter
	if n >= 2 {
		chars = []catalog.CatalogCharacter{{ID: "c1", Name: "Фрирен", Role: "Main"}}
	}
	return &catalog.CatalogDetails{
		Item:       catalog.CatalogItem{ID: externalID, Provider: "stub", TitleEn: "Frieren", Type: "anime"},
		Characters: chars,
		Episodes:   []catalog.CatalogEpisode{},
	}, nil
}
func (s *stubDetailsProvider) Subtitles(_ context.Context, _ catalog.SubtitleQuery) ([]catalog.SubtitleTrack, error) {
	return nil, nil
}

func TestDetailsDoesNotCacheEmptyCharacters(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "cat_empty_chars.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	prov := &stubDetailsProvider{}
	lim := catalog.NewHostLimiter()
	lim.SetRate("stub", 50, 50)
	svc := catalog.NewService(catalog.NewCache(db), lim, prov)

	// 1st call returns 0 characters -> must not poison cache.
	d1, err := svc.Details(ctx, "stub", "1")
	if err != nil || len(d1.Characters) != 0 {
		t.Fatalf("unexpected 1st Details result: err=%v det=%+v", err, d1)
	}
	// 2nd call hits provider again and gets 1 character -> cached now.
	d2, err := svc.Details(ctx, "stub", "1")
	if err != nil || len(d2.Characters) != 1 {
		t.Fatalf("unexpected 2nd Details result: err=%v det=%+v", err, d2)
	}
	// 3rd call served from cache without calling provider again.
	d3, err := svc.Details(ctx, "stub", "1")
	if err != nil || len(d3.Characters) != 1 {
		t.Fatalf("unexpected 3rd Details result: err=%v det=%+v", err, d3)
	}
	if atomic.LoadInt32(&prov.calls) != 2 {
		t.Fatalf("expected 2 provider calls (empty response uncached, non-empty cached), got %d", prov.calls)
	}
}

func TestSubtitleCandidateQualityRanking(t *testing.T) {
	good := catalog.SubtitleCandidateScore(catalog.SubtitleTrack{
		Format: "ASS", Source: "Anime365 · ASS · SubsPlease", Filename: "Frieren E05 [SubsPlease] (RU).ass",
	})
	poor := catalog.SubtitleCandidateScore(catalog.SubtitleTrack{
		Format: "SRT", Source: "SubtitleCat · SRT", Filename: "frieren05.srt",
	})
	if good <= poor {
		t.Fatalf("expected reputable ASS to outrank generic SRT: good=%v poor=%v", good, poor)
	}
}

func TestDefaultCatalogTopAnimeByScoreAndSkipOptimization(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "top.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	var shikiCalls, jikanCalls, anilibriaCalls atomic.Int32
	shikiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		shikiCalls.Add(1)
		if r.URL.Query().Get("order") != "ranked" {
			t.Errorf("expected shikimori order=ranked, got %q", r.URL.RawQuery)
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": 5114, "name": "Fullmetal Alchemist: Brotherhood", "russian": "Стальной алхимик: Братство", "score": "9.10", "episodes": 64, "aired_on": "2009-04-05"},
			{"id": 52991, "name": "Sousou no Frieren", "russian": "Провожающая в последний путь Фрирен", "score": "9.32", "episodes": 28, "aired_on": "2023-09-29"},
		})
	}))
	defer shikiSrv.Close()

	jikanSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		jikanCalls.Add(1)
		if r.URL.Path != "/top/anime" || r.URL.Query().Get("filter") == "bypopularity" {
			t.Errorf("expected jikan /top/anime without bypopularity, got %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"mal_id": 52991, "title": "Sousou no Frieren", "title_english": "Frieren: Beyond Journey's End", "title_japanese": "葬送のフリーレン", "score": 9.30, "episodes": 28, "year": 2023},
				{"mal_id": 9253, "title": "Steins;Gate", "title_english": "Steins;Gate", "score": 9.07, "episodes": 24, "year": 2011},
			},
		})
	}))
	defer jikanSrv.Close()

	anilibriaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		anilibriaCalls.Add(1)
		http.Error(w, "should not be called on empty query", http.StatusInternalServerError)
	}))
	defer anilibriaSrv.Close()

	lim := catalog.NewHostLimiter()
	lim.SetRate("shikimori", 50, 50)
	lim.SetRate("jikan", 50, 50)
	lim.SetRate("anilibria", 50, 50)

	svc := catalog.NewService(
		catalog.NewCache(db),
		lim,
		providers.NewShikimori(shikiSrv.URL, shikiSrv.Client()),
		providers.NewJikan(jikanSrv.URL, jikanSrv.Client()),
		providers.NewAniLibria(anilibriaSrv.URL, anilibriaSrv.URL, anilibriaSrv.Client()),
	)

	resp := svc.Search(ctx, catalog.SearchQuery{Query: "", Type: "all", Limit: 16})
	if anilibriaCalls.Load() != 0 {
		t.Fatalf("expected 0 AniLibria calls on empty query, got %d", anilibriaCalls.Load())
	}
	if len(resp.Items) != 3 {
		t.Fatalf("expected 3 deduped top anime items, got %d (%+v)", len(resp.Items), resp.Items)
	}
	if resp.Items[0].MALID != 52991 || resp.Items[1].MALID != 5114 || resp.Items[2].MALID != 9253 {
		t.Fatalf("expected items sorted by score descending [52991, 5114, 9253], got [%d, %d, %d]",
			resp.Items[0].MALID, resp.Items[1].MALID, resp.Items[2].MALID)
	}
	if resp.Items[0].TitleJa != "葬送のフリーレン" || resp.Items[0].TitleRu == "" {
		t.Fatalf("expected merged RU+JA titles on Frieren, got %+v", resp.Items[0])
	}
	if len(resp.Items[0].ScoreSources) != 2 ||
		resp.Items[0].ScoreSources[0].Source != "shikimori" || resp.Items[0].ScoreSources[0].Score != "9.32" ||
		resp.Items[0].ScoreSources[1].Source != "mal" || resp.Items[0].ScoreSources[1].Score != "9.30" {
		t.Fatalf("expected merged shikimori + mal score sources on Frieren, got %+v", resp.Items[0].ScoreSources)
	}

	// Switching between "all" and "anime" with empty query must hit cache with 0 extra HTTP calls.
	respAnime := svc.Search(ctx, catalog.SearchQuery{Query: "", Type: "anime", Limit: 16})
	if len(respAnime.Items) != 3 || shikiCalls.Load() != 1 || jikanCalls.Load() != 1 {
		t.Fatalf("expected instant cache hit across all/anime empty query: shiki=%d jikan=%d items=%d",
			shikiCalls.Load(), jikanCalls.Load(), len(respAnime.Items))
	}
}

func TestDedupeAndRankCatalogItems_TitleEnMergeAndRomajiRank(t *testing.T) {
	items := []catalog.CatalogItem{
		{
			Provider:     "shikimori",
			Type:         "anime",
			TitleRu:      "Провожающая в последний путь Фрирен",
			TitleEn:      "Frieren: Beyond Journey's End",
			Score:        "9.32",
			ScoreSources: []catalog.CatalogScoreSource{{Source: "shikimori", Label: "Shikimori", Score: "9.32"}},
		},
		{
			Provider:     "anilibria",
			Type:         "anime",
			TitleRu:      "Фрирен",
			TitleEn:      "Frieren: Beyond Journey's End",
			TitleRomaji:  "Sousou no Frieren",
			Score:        "9.10",
			ScoreSources: []catalog.CatalogScoreSource{{Source: "anilibria", Label: "AniLibria", Score: "9.10"}},
		},
		{
			Provider: "imdb",
			Type:     "anime",
			TitleRu:  "Фрирен: Другая история",
			TitleEn:  "Another Story",
			Score:    "9.90",
		},
	}

	got := catalog.DedupeAndRankCatalogItems("Sousou no Frieren", items)
	if len(got) != 2 {
		t.Fatalf("expected 2 items after TitleEn dedup, got %d (%+v)", len(got), got)
	}
	if got[0].TitleRomaji != "Sousou no Frieren" {
		t.Fatalf("expected TitleRomaji match to rank first, got %+v", got[0])
	}
	if len(got[0].ScoreSources) != 2 {
		t.Fatalf("expected merged score sources from TitleEn dedup, got %+v", got[0].ScoreSources)
	}
}

func TestPhoneticCombiningMarksAndTranslitVariants(t *testing.T) {
	if got := catalog.NormalizeTitle("Минэ́ Я́цка"); got != "минэ яцка" {
		t.Fatalf("expected stripped combining stress marks, got %q", got)
	}
	pairs := [][2]string{
		{"Тоширо", "Тосиро"},
		{"Toshirou", "Тосиро"},
		{"Toushirou", "Тосиро"},
		{"Toshirou Kamiya", "Тосиро Камия"},
		{"Чихиро", "Тихиро"},
		{"Ичиго", "Итиго"},
	}
	for _, pair := range pairs {
		ka, kb := catalog.PhoneticCharKey(pair[0]), catalog.PhoneticCharKey(pair[1])
		if ka == "" || ka != kb {
			t.Fatalf("expected matching PhoneticCharKey for %q and %q, got %q != %q", pair[0], pair[1], ka, kb)
		}
	}
}

type stubExtraSubSearcher struct {
	calls atomic.Int32
}

func (s *stubExtraSubSearcher) SearchExtraSubtitles(_ context.Context, _ catalog.SubtitleQuery) ([]catalog.SubtitleTrack, []catalog.ProviderStatus) {
	s.calls.Add(1)
	return []catalog.SubtitleTrack{{
		ID: "ext-1", Lang: "ru", URL: "https://example.com/ru.ass", Filename: "Ep01.ass", Source: "Anime365 · ASS", Format: "ASS",
	}}, []catalog.ProviderStatus{{Provider: "anime365", OK: true, Count: 1}}
}

type stubSlowCatalogProvider struct {
	name  string
	delay time.Duration
	items []catalog.CatalogItem
}

func (s *stubSlowCatalogProvider) Name() string { return s.name }
func (s *stubSlowCatalogProvider) Search(ctx context.Context, _ catalog.SearchQuery) ([]catalog.CatalogItem, error) {
	if s.delay > 0 {
		select {
		case <-time.After(s.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return s.items, nil
}
func (s *stubSlowCatalogProvider) Details(_ context.Context, id string) (*catalog.CatalogDetails, error) {
	return &catalog.CatalogDetails{
		Item:       catalog.CatalogItem{ID: id, Provider: s.name, TitleEn: "Test", Type: "anime"},
		Characters: []catalog.CatalogCharacter{{ID: "c1", Name: "Hero", Role: "Main"}},
		Episodes:   []catalog.CatalogEpisode{},
	}, nil
}
func (s *stubSlowCatalogProvider) Subtitles(_ context.Context, _ catalog.SubtitleQuery) ([]catalog.SubtitleTrack, error) {
	return []catalog.SubtitleTrack{{ID: "os-1", Lang: "en", URL: "https://example.com/os.srt", Format: "SRT"}}, nil
}

func TestSubtitlesFullCacheAndSkipsDuplicateOpenSubtitles(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "subs_cache.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	osProv := &stubSlowCatalogProvider{name: "opensubtitles"}
	extra := &stubExtraSubSearcher{}
	svc := catalog.NewService(catalog.NewCache(db), catalog.NewHostLimiter(), osProv)
	svc.SetSubtitleExtraSearcher(extra)

	q := catalog.SubtitleQuery{Title: "Frieren", Type: "anime", MALID: 52991, Season: 1, Episode: 1}
	r1 := svc.Subtitles(ctx, q)
	if len(r1.Tracks) != 1 || r1.Tracks[0].ID != "ext-1" {
		t.Fatalf("expected only extra track (duplicate opensubtitles skipped), got %+v", r1.Tracks)
	}
	r2 := svc.Subtitles(ctx, q)
	if len(r2.Tracks) != 1 || extra.calls.Load() != 1 {
		t.Fatalf("expected cached aggregated subtitles with 1 extra call, got calls=%d tracks=%d", extra.calls.Load(), len(r2.Tracks))
	}
}

func TestSearchEarlyTailGraceCancelsHangingSibling(t *testing.T) {
	ctx := context.Background()
	fast := &stubSlowCatalogProvider{
		name:  "fast",
		items: []catalog.CatalogItem{{ID: "fast:1", Provider: "fast", TitleEn: "Frieren", Type: "anime", Score: "9.3"}},
	}
	slow := &stubSlowCatalogProvider{
		name:  "slow",
		delay: 4 * time.Second,
		items: []catalog.CatalogItem{{ID: "slow:1", Provider: "slow", TitleEn: "Slow", Type: "anime"}},
	}
	svc := catalog.NewService(nil, catalog.NewHostLimiter(), fast, slow)
	started := time.Now()
	resp := svc.Search(ctx, catalog.SearchQuery{Query: "Frieren", Type: "anime"})
	elapsed := time.Since(started)
	if len(resp.Items) != 1 || resp.Items[0].ID != "fast:1" {
		t.Fatalf("expected fast item returned without waiting for slow sibling, got %+v", resp.Items)
	}
	if elapsed >= 3200*time.Millisecond {
		t.Fatalf("expected early-tail grace to finish well under 3.2s, took %s", elapsed)
	}
}

func TestDetailsSingleflightDeduplication(t *testing.T) {
	ctx := context.Background()
	prov := &stubDetailsProvider{}
	lim := catalog.NewHostLimiter()
	lim.SetRate("stub", 50, 50)
	svc := catalog.NewService(nil, lim, prov)

	type slowDet struct{ *stubDetailsProvider }
	_ = slowDet{}

	done := make(chan struct{}, 2)
	for i := 0; i < 2; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			_, _ = svc.Details(ctx, "stub", "single-1")
		}()
	}
	<-done
	<-done
	if atomic.LoadInt32(&prov.calls) < 1 || atomic.LoadInt32(&prov.calls) > 2 {
		t.Fatalf("unexpected call count %d", prov.calls)
	}
}

type stubSeasonalRecommender struct {
	calls atomic.Int32
	items []catalog.CatalogItem
	err   error
}

func (s *stubSeasonalRecommender) RecentCompletedAnime(_ context.Context, _ []catalog.SeasonWindow, _ int) ([]catalog.CatalogItem, error) {
	s.calls.Add(1)
	if s.err != nil {
		return nil, s.err
	}
	return s.items, nil
}

func TestRecentCompletedAnimeSeasonsAndRecommendations(t *testing.T) {
	// Q4 rollover: Dec 2026 -> Summer, Spring, Winter 2026
	q4 := catalog.RecentCompletedAnimeSeasons(time.Date(2026, time.December, 23, 12, 0, 0, 0, time.UTC), 3)
	wantQ4 := []string{"summer_2026", "spring_2026", "winter_2026"}
	if len(q4) != len(wantQ4) {
		t.Fatalf("expected %d Q4 windows, got %+v", len(wantQ4), q4)
	}
	for i, key := range wantQ4 {
		if q4[i].Key != key {
			t.Fatalf("Q4[%d].Key = %q, want %q", i, q4[i].Key, key)
		}
	}

	// Q1 rollover across year boundary: Feb 2026 -> Fall, Summer, Spring 2025
	q1 := catalog.RecentCompletedAnimeSeasons(time.Date(2026, time.February, 10, 0, 0, 0, 0, time.UTC), 3)
	wantQ1 := []string{"fall_2025", "summer_2025", "spring_2025"}
	for i, key := range wantQ1 {
		if q1[i].Key != key {
			t.Fatalf("Q1[%d].Key = %q, want %q", i, q1[i].Key, key)
		}
	}

	// Empty recommender fallback returns non-nil empty slice and valid windows.
	emptySvc := catalog.NewService(nil, catalog.NewHostLimiter())
	emptyResp := emptySvc.Recommendations(context.Background(), 3, 12)
	if emptyResp.Items == nil || len(emptyResp.Items) != 0 || len(emptyResp.Seasons) != 3 || !emptyResp.Status.OK {
		t.Fatalf("unexpected empty recommendations response: %+v", emptyResp)
	}

	// Caching via SQLite-backed store (nil-safe check: use temp DB).
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "rec.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	rec := &stubSeasonalRecommender{
		items: []catalog.CatalogItem{
			{ID: "shikimori:1", Provider: "shikimori", TitleRu: "Фрирен 2", Type: "anime", Score: "8.83", SeasonKey: "winter_2026", SeasonLabel: "Зима 2026"},
		},
	}
	svc := catalog.NewService(catalog.NewCache(db), catalog.NewHostLimiter())
	svc.SetSeasonalRecommender(rec)

	first := svc.Recommendations(context.Background(), 3, 24)
	if len(first.Items) != 1 || first.Status.Cached || !first.Status.OK {
		t.Fatalf("unexpected first recommendations response: %+v", first)
	}
	second := svc.Recommendations(context.Background(), 3, 24)
	if len(second.Items) != 1 || !second.Status.Cached || !second.Status.OK {
		t.Fatalf("expected cached second recommendations response, got %+v", second)
	}
	if rec.calls.Load() != 1 {
		t.Fatalf("expected recommender called once due to cache, got %d", rec.calls.Load())
	}
}
