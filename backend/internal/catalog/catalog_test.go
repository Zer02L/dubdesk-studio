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
