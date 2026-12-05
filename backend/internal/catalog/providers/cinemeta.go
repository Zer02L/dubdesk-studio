package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

// Cinemeta implements CatalogProvider for Stremio's Cinemeta IMDb series/movie catalog.
type Cinemeta struct {
	BaseURL string
	Client  *http.Client
}

func NewCinemeta(baseURL string, client *http.Client) *Cinemeta {
	if baseURL == "" {
		baseURL = "https://v3-cinemeta.strem.io"
	}
	return &Cinemeta{BaseURL: strings.TrimRight(baseURL, "/"), Client: client}
}

func (c *Cinemeta) Name() string { return "cinemeta" }

func (c *Cinemeta) Search(ctx context.Context, q catalog.SearchQuery) ([]catalog.CatalogItem, error) {
	if strings.TrimSpace(q.Query) == "" {
		return nil, nil
	}
	cTypes := []string{"series", "movie"}
	switch q.Type {
	case "series", "movie":
		cTypes = []string{q.Type}
	case "anime":
		return nil, nil
	}

	var items []catalog.CatalogItem
	for _, ct := range cTypes {
		endpoint := fmt.Sprintf("%s/catalog/%s/top/search=%s.json", c.BaseURL, ct, url.PathEscape(q.Query))
		var resp struct {
			Metas []struct {
				ID          string `json:"id"`
				IMDbID      string `json:"imdb_id"`
				Name        string `json:"name"`
				Type        string `json:"type"`
				ReleaseInfo string `json:"releaseInfo"`
				Poster      string `json:"poster"`
				Description string `json:"description"`
			} `json:"metas"`
		}
		if err := doGetJSON(ctx, c.Client, endpoint, nil, &resp); err != nil {
			continue
		}
		for _, m := range resp.Metas {
			imdb := m.IMDbID
			if imdb == "" {
				imdb = m.ID
			}
			year := 0
			if len(m.ReleaseInfo) >= 4 {
				year, _ = strconv.Atoi(m.ReleaseInfo[:4])
			}
			items = append(items, catalog.CatalogItem{
				ID:       fmt.Sprintf("cinemeta:%s:%s", ct, imdb),
				Provider: c.Name(),
				IMDbID:   imdb,
				TitleEn:  m.Name,
				Type:     ct,
				Year:     year,
				Poster:   m.Poster,
				Synopsis: m.Description,
			})
		}
	}
	return items, nil
}

func (c *Cinemeta) Details(ctx context.Context, externalID string) (*catalog.CatalogDetails, error) {
	trimmed := strings.TrimPrefix(externalID, "cinemeta:")
	cType, imdbID, found := strings.Cut(trimmed, ":")
	if !found {
		cType = "series"
		imdbID = trimmed
	}

	var resp struct {
		Meta struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Poster      string `json:"poster"`
			Description string `json:"description"`
			Videos      []struct {
				Season  int    `json:"season"`
				Episode int    `json:"episode"`
				Title   string `json:"title"`
			} `json:"videos"`
		} `json:"meta"`
	}
	endpoint := fmt.Sprintf("%s/meta/%s/%s.json", c.BaseURL, cType, url.PathEscape(imdbID))
	if err := doGetJSON(ctx, c.Client, endpoint, nil, &resp); err != nil {
		return nil, err
	}
	eps := make([]catalog.CatalogEpisode, 0, len(resp.Meta.Videos))
	for _, v := range resp.Meta.Videos {
		eps = append(eps, catalog.CatalogEpisode{
			Number: v.Episode,
			Title:  fmt.Sprintf("S%02dE%02d · %s", v.Season, v.Episode, v.Title),
		})
	}
	return &catalog.CatalogDetails{
		Item: catalog.CatalogItem{
			ID:       fmt.Sprintf("cinemeta:%s:%s", cType, imdbID),
			Provider: c.Name(),
			IMDbID:   imdbID,
			TitleEn:  resp.Meta.Name,
			Type:     cType,
			Poster:   resp.Meta.Poster,
			Synopsis: resp.Meta.Description,
		},
		Characters: []catalog.CatalogCharacter{},
		Episodes:   eps,
	}, nil
}

func (c *Cinemeta) Subtitles(_ context.Context, _ catalog.SubtitleQuery) ([]catalog.SubtitleTrack, error) {
	return nil, nil
}

// ResolveIMDbIDByTitle searches Cinemeta for the best IMDb tt-ID matching a title.
func ResolveIMDbIDByTitle(ctx context.Context, client *http.Client, baseURL, title, preferredType string) string {
	clean := strings.TrimSpace(title)
	if clean == "" {
		return ""
	}
	if baseURL == "" {
		baseURL = "https://v3-cinemeta.strem.io"
	}
	baseURL = strings.TrimRight(baseURL, "/")
	order := []string{"series", "movie"}
	if preferredType == "movie" {
		order = []string{"movie", "series"}
	}
	for _, ct := range order {
		endpoint := fmt.Sprintf("%s/catalog/%s/top/search=%s.json", baseURL, ct, url.PathEscape(clean))
		var resp struct {
			Metas []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"metas"`
		}
		if err := doGetJSON(ctx, client, endpoint, nil, &resp); err != nil {
			continue
		}
		for _, m := range resp.Metas {
			if strings.HasPrefix(m.ID, "tt") && catalog.ComputeTitleSimilarity(clean, m.Name) >= 0.45 {
				return m.ID
			}
		}
	}
	return ""
}
