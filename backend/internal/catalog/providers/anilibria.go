package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

// AniLibria implements CatalogProvider for anilibria.top API v1 (with direct HLS episode links).
type AniLibria struct {
	BaseURL string
	HostURL string
	Client  *http.Client
}

func NewAniLibria(baseURL, hostURL string, client *http.Client) *AniLibria {
	if baseURL == "" {
		baseURL = "https://anilibria.top/api/v1"
	}
	if hostURL == "" {
		hostURL = "https://anilibria.top"
	}
	return &AniLibria{
		BaseURL: strings.TrimRight(baseURL, "/"),
		HostURL: strings.TrimRight(hostURL, "/"),
		Client:  client,
	}
}

func (a *AniLibria) Name() string { return "anilibria" }

type aniRelease struct {
	ID   int64 `json:"id"`
	Name struct {
		Main    string `json:"main"`
		English string `json:"english"`
	} `json:"name"`
	Year          int    `json:"year"`
	EpisodesTotal int    `json:"episodes_total"`
	Description   string `json:"description"`
	Poster        struct {
		Src          string `json:"src"`
		OptimizedSrc string `json:"optimized_src"`
	} `json:"poster"`
	Episodes []struct {
		Ordinal  int    `json:"ordinal"`
		Name     string `json:"name"`
		Duration int    `json:"duration"`
		HLS480   string `json:"hls_480"`
		HLS720   string `json:"hls_720"`
		HLS1080  string `json:"hls_1080"`
	} `json:"episodes"`
}

func (a *AniLibria) Search(ctx context.Context, q catalog.SearchQuery) ([]catalog.CatalogItem, error) {
	if q.Type != "" && q.Type != "all" && q.Type != "anime" {
		return nil, nil
	}
	endpoint := fmt.Sprintf("%s/anime/catalog/releases?limit=12", a.BaseURL)
	if strings.TrimSpace(q.Query) != "" {
		endpoint = fmt.Sprintf("%s/app/search/releases?query=%s", a.BaseURL, url.QueryEscape(q.Query))
	}

	var raw []aniRelease
	if err := doGetJSON(ctx, a.Client, endpoint, nil, &raw); err != nil {
		return nil, err
	}

	items := make([]catalog.CatalogItem, 0, len(raw))
	for _, r := range raw {
		poster := r.Poster.OptimizedSrc
		if poster == "" {
			poster = r.Poster.Src
		}
		if poster != "" && !strings.HasPrefix(poster, "http") {
			poster = a.HostURL + poster
		}
		titleEn := r.Name.English
		if titleEn == "" {
			titleEn = r.Name.Main
		}
		items = append(items, catalog.CatalogItem{
			ID:            fmt.Sprintf("anilibria:%d", r.ID),
			Provider:      a.Name(),
			AniLibriaID:   r.ID,
			TitleEn:       titleEn,
			TitleRu:       r.Name.Main,
			Type:          "anime",
			Year:          r.Year,
			EpisodesCount: r.EpisodesTotal,
			Poster:        poster,
			Synopsis:      r.Description,
		})
	}
	return items, nil
}

func (a *AniLibria) Details(ctx context.Context, externalID string) (*catalog.CatalogDetails, error) {
	idStr := strings.TrimPrefix(externalID, "anilibria:")
	var rel aniRelease
	if err := doGetJSON(ctx, a.Client, fmt.Sprintf("%s/anime/releases/%s", a.BaseURL, url.PathEscape(idStr)), nil, &rel); err != nil {
		return nil, err
	}

	poster := rel.Poster.OptimizedSrc
	if poster == "" {
		poster = rel.Poster.Src
	}
	if poster != "" && !strings.HasPrefix(poster, "http") {
		poster = a.HostURL + poster
	}
	eps := make([]catalog.CatalogEpisode, 0, len(rel.Episodes))
	for _, ep := range rel.Episodes {
		hls := ep.HLS1080
		if hls == "" {
			hls = ep.HLS720
		}
		if hls == "" {
			hls = ep.HLS480
		}
		eps = append(eps, catalog.CatalogEpisode{
			Number:      ep.Ordinal,
			Title:       ep.Name,
			DurationSec: ep.Duration,
			HLSURL:      hls,
			HLS1080URL:  ep.HLS1080,
			HLS720URL:   ep.HLS720,
		})
	}
	titleEn := rel.Name.English
	if titleEn == "" {
		titleEn = rel.Name.Main
	}
	return &catalog.CatalogDetails{
		Item: catalog.CatalogItem{
			ID:            fmt.Sprintf("anilibria:%d", rel.ID),
			Provider:      a.Name(),
			AniLibriaID:   rel.ID,
			TitleEn:       titleEn,
			TitleRu:       rel.Name.Main,
			Type:          "anime",
			Year:          rel.Year,
			EpisodesCount: rel.EpisodesTotal,
			Poster:        poster,
			Synopsis:      rel.Description,
		},
		Characters: []catalog.CatalogCharacter{},
		Episodes:   eps,
	}, nil
}

func (a *AniLibria) Subtitles(_ context.Context, _ catalog.SubtitleQuery) ([]catalog.SubtitleTrack, error) {
	return nil, nil
}
