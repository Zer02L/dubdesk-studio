package api

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
)

func (s *Server) registerCatalogRoutes() {
	type SearchIn struct {
		Query string `query:"q"`
		Type  string `query:"type"`
		Limit int    `query:"limit"`
	}
	type SearchOut struct {
		Body catalog.SearchResponse
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "search-catalog",
		Method:      http.MethodGet,
		Path:        "/api/catalog/search",
		Summary:     "Search online anime/series/movie metadata across isolated providers",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *SearchIn) (*SearchOut, error) {
		if s.deps.Catalog == nil {
			return &SearchOut{Body: catalog.SearchResponse{Items: []catalog.CatalogItem{}, Statuses: []catalog.ProviderStatus{}}}, nil
		}
		resp := s.deps.Catalog.Search(ctx, catalog.SearchQuery{
			Query: in.Query,
			Type:  in.Type,
			Limit: in.Limit,
		})
		return &SearchOut{Body: resp}, nil
	})

	type DetailsIn struct {
		Provider string `query:"provider" required:"true"`
		ID       string `query:"id" required:"true"`
	}
	type DetailsOut struct {
		Body catalog.CatalogDetails
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "get-catalog-details",
		Method:      http.MethodGet,
		Path:        "/api/catalog/details",
		Summary:     "Get cast characters, episodes, and direct streams from a catalog provider",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *DetailsIn) (*DetailsOut, error) {
		if s.deps.Catalog == nil {
			return nil, humaNotFound("catalog disabled")
		}
		det, err := s.deps.Catalog.Details(ctx, in.Provider, in.ID)
		if err != nil {
			return nil, humaBadRequest(err)
		}
		return &DetailsOut{Body: *det}, nil
	})

	type SubSearchIn struct {
		Title   string `query:"title"`
		IMDbID  string `query:"imdb_id"`
		MALID   int64  `query:"mal_id"`
		Season  int    `query:"season"`
		Episode int    `query:"episode"`
	}
	type SubSearchOut struct {
		Body catalog.SubtitlesResponse
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "search-catalog-subtitles",
		Method:      http.MethodGet,
		Path:        "/api/catalog/subtitles",
		Summary:     "Search external RU/EN subtitle tracks",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *SubSearchIn) (*SubSearchOut, error) {
		if s.deps.Catalog == nil {
			return &SubSearchOut{Body: catalog.SubtitlesResponse{Tracks: []catalog.SubtitleTrack{}, Statuses: []catalog.ProviderStatus{}}}, nil
		}
		resp := s.deps.Catalog.Subtitles(ctx, catalog.SubtitleQuery{
			Title:   in.Title,
			IMDbID:  in.IMDbID,
			MALID:   in.MALID,
			Season:  in.Season,
			Episode: in.Episode,
		})
		return &SubSearchOut{Body: resp}, nil
	})

	type ImportRemoteSubIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			URL         string `json:"url" minLength:"1"`
			AsSecondary bool   `json:"as_secondary,omitempty"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "import-catalog-subtitles",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/catalog/import-subtitles",
		Summary:     "Download an online subtitle file from an allowlisted HTTPS source and import cues",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *ImportRemoteSubIn) (*struct{ Body ProjectSnapshotDTO }, error) {
		proj, err := s.deps.DB.ReadQ.GetProject(ctx, in.ProjectID)
		if err != nil {
			return nil, humaNotFound("project not found")
		}
		u, err := url.Parse(in.Body.URL)
		if err != nil || !strings.EqualFold(u.Scheme, "https") || !isAllowedSubtitleHost(u.Hostname()) {
			return nil, humaBadRequest(errorsNew("subtitle URL host not in HTTPS allowlist"))
		}

		client := &http.Client{Timeout: 10 * time.Second}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, humaBadRequest(err)
		}
		req.Header.Set("User-Agent", "DubDeskStudio/2.0")
		resp, err := client.Do(req)
		if err != nil {
			return nil, humaInternal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode >= 300 {
			return nil, humaBadRequest(errorsNew("remote subtitle download failed"))
		}

		raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if err != nil {
			return nil, humaInternal(err)
		}
		parsed, err := subtitles.Parse(raw, "auto")
		if err != nil {
			return nil, humaBadRequest(err)
		}
		if err := s.importParsedSubtitles(ctx, proj, parsed, raw, in.Body.AsSecondary); err != nil {
			return nil, humaInternal(err)
		}
		snap, err := s.loadProjectSnapshot(ctx, proj.ID)
		if err != nil {
			return nil, humaInternal(err)
		}
		return &struct{ Body ProjectSnapshotDTO }{Body: *snap}, nil
	})
}

func isAllowedSubtitleHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	allowed := []string{
		"opensubtitles.org",
		"dl.opensubtitles.org",
		"opensubtitles-v3.strem.io",
		"smotret-anime.co",
		"smotret-anime.com",
		"anilibria.top",
		"subtitlecat.com",
	}
	for _, a := range allowed {
		if h == a || strings.HasSuffix(h, "."+a) {
			return true
		}
	}
	return false
}
