package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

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

func (c *Cinemeta) CanSearch(q catalog.SearchQuery) bool {
	return strings.TrimSpace(q.Query) != "" && q.Type != "anime"
}

func (c *Cinemeta) Search(ctx context.Context, q catalog.SearchQuery) ([]catalog.CatalogItem, error) {
	if !c.CanSearch(q) {
		return nil, nil
	}
	cTypes := []string{"series", "movie"}
	switch q.Type {
	case "series", "movie":
		cTypes = []string{q.Type}
	case "anime":
		return nil, nil
	}

	perType := make([][]catalog.CatalogItem, len(cTypes))
	var wg sync.WaitGroup
	for idx, ct := range cTypes {
		wg.Add(1)
		go func(i int, cType string) {
			defer wg.Done()
			endpoint := fmt.Sprintf("%s/catalog/%s/top/search=%s.json", c.BaseURL, cType, url.PathEscape(q.Query))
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
				return
			}
			out := make([]catalog.CatalogItem, 0, len(resp.Metas))
			for _, m := range resp.Metas {
				imdb := m.IMDbID
				if imdb == "" {
					imdb = m.ID
				}
				year := 0
				if len(m.ReleaseInfo) >= 4 {
					year, _ = strconv.Atoi(m.ReleaseInfo[:4])
				}
				out = append(out, catalog.CatalogItem{
					ID:       fmt.Sprintf("cinemeta:%s:%s", cType, imdb),
					Provider: c.Name(),
					IMDbID:   imdb,
					TitleEn:  m.Name,
					Type:     cType,
					Year:     year,
					Poster:   m.Poster,
					Synopsis: m.Description,
				})
			}
			perType[i] = out
		}(idx, ct)
	}
	wg.Wait()
	var items []catalog.CatalogItem
	for _, list := range perType {
		items = append(items, list...)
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
			ID          string   `json:"id"`
			Name        string   `json:"name"`
			Poster      string   `json:"poster"`
			Description string   `json:"description"`
			Cast        []string `json:"cast"`
			Videos      []struct {
				Season     int    `json:"season"`
				Episode    int    `json:"episode"`
				Name       string `json:"name"`
				Title      string `json:"title"`
				FirstAired string `json:"firstAired"`
				Released   string `json:"released"`
			} `json:"videos"`
		} `json:"meta"`
	}
	endpoint := fmt.Sprintf("%s/meta/%s/%s.json", c.BaseURL, cType, url.PathEscape(imdbID))
	if err := doGetJSON(ctx, c.Client, endpoint, nil, &resp); err != nil {
		return nil, err
	}

	eps := make([]catalog.CatalogEpisode, 0, len(resp.Meta.Videos))
	if cType != "movie" {
		hasRegularSeason := false
		for _, v := range resp.Meta.Videos {
			if v.Season >= 1 && v.Episode >= 1 {
				hasRegularSeason = true
				break
			}
		}
		for _, v := range resp.Meta.Videos {
			if v.Episode <= 0 {
				continue
			}
			if hasRegularSeason && v.Season == 0 {
				continue
			}
			epTitle := strings.TrimSpace(v.Name)
			if epTitle == "" {
				epTitle = strings.TrimSpace(v.Title)
			}
			if epTitle == "" {
				epTitle = fmt.Sprintf("Серия %d", v.Episode)
			}
			aired := strings.TrimSpace(v.FirstAired)
			if aired == "" {
				aired = strings.TrimSpace(v.Released)
			}
			if len(aired) > 10 {
				aired = aired[:10]
			}
			season := v.Season
			if season <= 0 {
				season = 1
			}
			eps = append(eps, catalog.CatalogEpisode{
				Season: season,
				Number: v.Episode,
				Title:  epTitle,
				Aired:  aired,
			})
		}
		sort.SliceStable(eps, func(i, j int) bool {
			if eps[i].Season != eps[j].Season {
				return eps[i].Season < eps[j].Season
			}
			return eps[i].Number < eps[j].Number
		})
	}

	chars := make([]catalog.CatalogCharacter, 0, len(resp.Meta.Cast))
	for i, actorName := range resp.Meta.Cast {
		trimmed := strings.TrimSpace(actorName)
		if trimmed == "" {
			continue
		}
		chars = append(chars, catalog.CatalogCharacter{
			ID:   fmt.Sprintf("cinemeta-cast-%d", i),
			Name: trimmed,
			Role: "Main",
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
		Characters: chars,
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
	rctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	order := []string{"series", "movie"}
	if preferredType == "movie" {
		order = []string{"movie", "series"}
	}
	found := make([]string, len(order))
	var wg sync.WaitGroup
	for idx, ct := range order {
		wg.Add(1)
		go func(i int, cType string) {
			defer wg.Done()
			endpoint := fmt.Sprintf("%s/catalog/%s/top/search=%s.json", baseURL, cType, url.PathEscape(clean))
			var resp struct {
				Metas []struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"metas"`
			}
			if err := doGetJSON(rctx, client, endpoint, nil, &resp); err != nil {
				return
			}
			for _, m := range resp.Metas {
				if strings.HasPrefix(m.ID, "tt") && catalog.ComputeTitleSimilarity(clean, m.Name) >= 0.45 {
					found[i] = m.ID
					return
				}
			}
		}(idx, ct)
	}
	wg.Wait()
	for _, id := range found {
		if id != "" {
			return id
		}
	}
	return ""
}
