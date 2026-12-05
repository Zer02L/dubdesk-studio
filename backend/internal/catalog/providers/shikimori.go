package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

// Shikimori implements CatalogProvider for shikimori.io JSON API.
type Shikimori struct {
	BaseURL string
	Client  *http.Client
}

func NewShikimori(baseURL string, client *http.Client) *Shikimori {
	if baseURL == "" {
		baseURL = "https://shikimori.io"
	}
	return &Shikimori{BaseURL: strings.TrimRight(baseURL, "/"), Client: client}
}

func (s *Shikimori) Name() string { return "shikimori" }

func (s *Shikimori) Search(ctx context.Context, q catalog.SearchQuery) ([]catalog.CatalogItem, error) {
	if q.Type != "" && q.Type != "all" && q.Type != "anime" {
		return nil, nil
	}
	limit := q.Limit
	if limit <= 0 || limit > 20 {
		limit = 12
	}
	endpoint := fmt.Sprintf("%s/api/animes?limit=%d&order=ranked", s.BaseURL, limit)
	if strings.TrimSpace(q.Query) != "" {
		endpoint = fmt.Sprintf("%s/api/animes?search=%s&limit=%d&order=popularity", s.BaseURL, url.QueryEscape(q.Query), limit)
	}

	var rows []struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		Russian  string `json:"russian"`
		Score    string `json:"score"`
		Episodes int    `json:"episodes"`
		AiredOn  string `json:"aired_on"`
		Image    struct {
			Original string `json:"original"`
		} `json:"image"`
	}
	if err := doGetJSON(ctx, s.Client, endpoint, nil, &rows); err != nil {
		return nil, err
	}

	items := make([]catalog.CatalogItem, 0, len(rows))
	for _, a := range rows {
		year := 0
		if len(a.AiredOn) >= 4 {
			year, _ = strconv.Atoi(a.AiredOn[:4])
		}
		poster := ""
		if a.Image.Original != "" {
			if strings.HasPrefix(a.Image.Original, "http") {
				poster = a.Image.Original
			} else {
				poster = s.BaseURL + a.Image.Original
			}
		}
		items = append(items, catalog.CatalogItem{
			ID:            fmt.Sprintf("shikimori:%d", a.ID),
			Provider:      s.Name(),
			MALID:         a.ID,
			TitleEn:       a.Name,
			TitleRomaji:   a.Name,
			TitleRu:       a.Russian,
			Type:          "anime",
			Year:          year,
			EpisodesCount: a.Episodes,
			Poster:        poster,
			Score:         a.Score,
		})
	}
	return items, nil
}

func (s *Shikimori) Details(ctx context.Context, externalID string) (*catalog.CatalogDetails, error) {
	idStr := strings.TrimPrefix(externalID, "shikimori:")
	var info struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		Russian  string `json:"russian"`
		Score    string `json:"score"`
		Episodes int    `json:"episodes"`
		Duration int    `json:"duration"`
		AiredOn  string `json:"aired_on"`
		Desc     string `json:"description"`
		Image    struct {
			Original string `json:"original"`
		} `json:"image"`
	}
	if err := doGetJSON(ctx, s.Client, fmt.Sprintf("%s/api/animes/%s", s.BaseURL, url.PathEscape(idStr)), nil, &info); err != nil {
		return nil, err
	}

	var roles []struct {
		Roles     []string `json:"roles"`
		Character *struct {
			ID      int64  `json:"id"`
			Name    string `json:"name"`
			Russian string `json:"russian"`
			Image   struct {
				Original string `json:"original"`
			} `json:"image"`
		} `json:"character"`
	}
	_ = doGetJSON(ctx, s.Client, fmt.Sprintf("%s/api/animes/%s/roles", s.BaseURL, url.PathEscape(idStr)), nil, &roles)

	chars := make([]catalog.CatalogCharacter, 0)
	for _, r := range roles {
		if r.Character == nil {
			continue
		}
		roleName := "Supporting"
		for _, tag := range r.Roles {
			if strings.EqualFold(tag, "Main") {
				roleName = "Main"
				break
			}
		}
		avatar := ""
		if r.Character.Image.Original != "" {
			if strings.HasPrefix(r.Character.Image.Original, "http") {
				avatar = r.Character.Image.Original
			} else {
				avatar = s.BaseURL + r.Character.Image.Original
			}
		}
		name := strings.TrimSpace(r.Character.Russian)
		if name == "" {
			name = strings.TrimSpace(r.Character.Name)
		}
		chars = append(chars, catalog.CatalogCharacter{
			ID:      fmt.Sprintf("shiki-char-%d", r.Character.ID),
			Name:    name,
			Role:    roleName,
			Aliases: buildCharacterAliases(r.Character.Name, r.Character.Russian),
			Avatar:  avatar,
		})
	}
	sort.SliceStable(chars, func(i, j int) bool {
		return chars[i].Role == "Main" && chars[j].Role != "Main"
	})
	if len(chars) > 28 {
		chars = chars[:28]
	}

	eps := make([]catalog.CatalogEpisode, 0, info.Episodes)
	durSec := info.Duration * 60
	if durSec <= 0 {
		durSec = 1440
	}
	for i := 1; i <= info.Episodes && i <= 100; i++ {
		eps = append(eps, catalog.CatalogEpisode{
			Number:      i,
			Title:       fmt.Sprintf("Серия %d", i),
			DurationSec: durSec,
		})
	}

	year := 0
	if len(info.AiredOn) >= 4 {
		year, _ = strconv.Atoi(info.AiredOn[:4])
	}
	poster := ""
	if info.Image.Original != "" {
		poster = s.BaseURL + info.Image.Original
	}
	return &catalog.CatalogDetails{
		Item: catalog.CatalogItem{
			ID:            fmt.Sprintf("shikimori:%d", info.ID),
			Provider:      s.Name(),
			MALID:         info.ID,
			TitleEn:       info.Name,
			TitleRu:       info.Russian,
			Type:          "anime",
			Year:          year,
			EpisodesCount: info.Episodes,
			Poster:        poster,
			Score:         info.Score,
			Synopsis:      info.Desc,
		},
		Characters: chars,
		Episodes:   eps,
	}, nil
}

func (s *Shikimori) Subtitles(_ context.Context, _ catalog.SubtitleQuery) ([]catalog.SubtitleTrack, error) {
	return nil, nil
}
