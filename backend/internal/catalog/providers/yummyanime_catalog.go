package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

const (
	defaultRuYummyCatalogURL = "https://ru.yummyani.me/api"
	fallbackYaniCatalogURL   = "https://api.yani.tv"
)

var reAnyCyrillic = regexp.MustCompile(`[а-яёА-ЯЁіІїЇєЄґҐ]`)

// YummyAnimeCatalog queries ru.yummyani.me/api (with api.yani.tv fallback) for Russian anime catalog search with MAL IDs.
type YummyAnimeCatalog struct {
	BaseURL string
	Client  *http.Client
}

func NewYummyAnimeCatalog(baseURL string, client *http.Client) *YummyAnimeCatalog {
	if baseURL == "" {
		baseURL = defaultRuYummyCatalogURL
	}
	return &YummyAnimeCatalog{BaseURL: strings.TrimRight(baseURL, "/"), Client: client}
}

func (y *YummyAnimeCatalog) Name() string { return "yummyanime" }

func (y *YummyAnimeCatalog) getJSONWithFallback(ctx context.Context, path string, dst any) error {
	err := doGetJSON(ctx, y.Client, y.BaseURL+path, nil, dst)
	if err != nil && y.BaseURL == defaultRuYummyCatalogURL {
		return doGetJSON(ctx, y.Client, fallbackYaniCatalogURL+path, nil, dst)
	}
	return err
}

type yaniAnimeItem struct {
	AnimeID int64  `json:"anime_id"`
	Title   string `json:"title"`
	Year    int    `json:"year"`
	Type    struct {
		Shortname string `json:"shortname"`
	} `json:"type"`
	Poster struct {
		Fullsize string `json:"fullsize"`
		Medium   string `json:"medium"`
		Big      string `json:"big"`
	} `json:"poster"`
	Rating struct {
		Average float64 `json:"average"`
	} `json:"rating"`
	Description string   `json:"description"`
	OtherTitles []string `json:"other_titles"`
	Episodes    struct {
		Count int `json:"count"`
	} `json:"episodes"`
	RemoteIDs struct {
		MyAnimeListID int64 `json:"myanimelist_id"`
	} `json:"remote_ids"`
}

func extractYaniOtherTitles(otherTitles []string, titleRu, knownTitleEn string) (titleEn, titleRomaji, titleJa string) {
	titleEn = strings.TrimSpace(knownTitleEn)
	for _, raw := range otherTitles {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		if reJapaneseChars.MatchString(t) {
			if titleJa == "" {
				titleJa = t
			}
			continue
		}
		if reAnyCyrillic.MatchString(t) {
			continue
		}
		if titleEn == "" {
			titleEn = t
		} else if titleRomaji == "" && !strings.EqualFold(t, titleEn) {
			titleRomaji = t
		}
	}
	if titleEn == "" {
		titleEn = titleRu
	}
	return titleEn, titleRomaji, titleJa
}

func (y *YummyAnimeCatalog) CanSearch(q catalog.SearchQuery) bool {
	return (q.Type == "" || q.Type == "all" || q.Type == "anime" || q.Type == "movie") &&
		len([]rune(strings.TrimSpace(q.Query))) >= 2
}

func (y *YummyAnimeCatalog) Search(ctx context.Context, q catalog.SearchQuery) ([]catalog.CatalogItem, error) {
	if !y.CanSearch(q) {
		return nil, nil
	}
	clean := strings.TrimSpace(q.Query)
	limit := q.Limit
	if limit <= 0 || limit > 15 {
		limit = 10
	}
	path := fmt.Sprintf("/search?q=%s&limit=%d", url.QueryEscape(clean), limit)
	var payload struct {
		Response []yaniAnimeItem `json:"response"`
	}
	if err := y.getJSONWithFallback(ctx, path, &payload); err != nil {
		return nil, err
	}

	items := make([]catalog.CatalogItem, 0, len(payload.Response))
	for _, a := range payload.Response {
		titleRu := strings.TrimSpace(a.Title)
		if titleRu == "" {
			continue
		}
		malID := a.RemoteIDs.MyAnimeListID
		mediaType := "anime"
		if strings.Contains(strings.ToLower(a.Type.Shortname), "фильм") {
			mediaType = "movie"
		}
		if q.Type == "movie" && mediaType != "movie" {
			continue
		}
		poster := catalog.SanitizeHTTPSURL(a.Poster.Big)
		if poster == "" {
			poster = catalog.SanitizeHTTPSURL(a.Poster.Medium)
		}
		if poster == "" {
			poster = catalog.SanitizeHTTPSURL(a.Poster.Fullsize)
		}
		score := ""
		var scoreSources []catalog.CatalogScoreSource
		if a.Rating.Average > 0 {
			score = fmt.Sprintf("%.1f", a.Rating.Average)
			scoreSources = []catalog.CatalogScoreSource{{Source: "yummyanime", Label: "YummyAnime", Score: score}}
		}
		known := catalog.KnownMALToIMDb[malID]
		titleEn, titleRomaji, titleJa := extractYaniOtherTitles(a.OtherTitles, titleRu, known.TitleEn)
		itemID := fmt.Sprintf("yummyanime:%d", a.AnimeID)
		items = append(items, catalog.CatalogItem{
			ID:            itemID,
			Provider:      y.Name(),
			MALID:         malID,
			IMDbID:        known.IMDbID,
			TitleEn:       titleEn,
			TitleRomaji:   titleRomaji,
			TitleRu:       titleRu,
			TitleJa:       titleJa,
			Type:          mediaType,
			Year:          a.Year,
			EpisodesCount: a.Episodes.Count,
			Poster:        poster,
			Score:         score,
			ScoreSources:  scoreSources,
			Synopsis:      a.Description,
		})
	}
	return items, nil
}

func (y *YummyAnimeCatalog) Details(ctx context.Context, externalID string) (*catalog.CatalogDetails, error) {
	if strings.HasPrefix(externalID, "mal:") {
		return nil, fmt.Errorf("yummyanime: cannot lookup directly by mal id %s", externalID)
	}
	idStr := strings.TrimPrefix(externalID, "yummyanime:")
	if strings.TrimSpace(idStr) == "" {
		return nil, catalog.ErrNotSupported
	}
	var payload struct {
		Response *yaniAnimeItem `json:"response"`
	}
	if err := y.getJSONWithFallback(ctx, fmt.Sprintf("/anime/%s", url.PathEscape(idStr)), &payload); err != nil {
		return nil, err
	}
	if payload.Response == nil {
		return nil, fmt.Errorf("yummyanime %s not found", idStr)
	}
	a := payload.Response
	titleRu := strings.TrimSpace(a.Title)
	malID := a.RemoteIDs.MyAnimeListID
	known := catalog.KnownMALToIMDb[malID]
	titleEn, titleRomaji, titleJa := extractYaniOtherTitles(a.OtherTitles, titleRu, known.TitleEn)
	poster := catalog.SanitizeHTTPSURL(a.Poster.Big)
	if poster == "" {
		poster = catalog.SanitizeHTTPSURL(a.Poster.Medium)
	}
	if poster == "" {
		poster = catalog.SanitizeHTTPSURL(a.Poster.Fullsize)
	}
	mediaType := "anime"
	if strings.Contains(strings.ToLower(a.Type.Shortname), "фильм") {
		mediaType = "movie"
	}
	score := ""
	var scoreSources []catalog.CatalogScoreSource
	if a.Rating.Average > 0 {
		score = fmt.Sprintf("%.1f", a.Rating.Average)
		scoreSources = []catalog.CatalogScoreSource{{Source: "yummyanime", Label: "YummyAnime", Score: score}}
	}
	return &catalog.CatalogDetails{
		Item: catalog.CatalogItem{
			ID:            externalID,
			Provider:      y.Name(),
			MALID:         malID,
			IMDbID:        known.IMDbID,
			TitleEn:       titleEn,
			TitleRomaji:   titleRomaji,
			TitleRu:       titleRu,
			TitleJa:       titleJa,
			Type:          mediaType,
			Year:          a.Year,
			EpisodesCount: a.Episodes.Count,
			Poster:        poster,
			Score:         score,
			ScoreSources:  scoreSources,
			Synopsis:      a.Description,
		},
		Characters: []catalog.CatalogCharacter{},
		Episodes:   []catalog.CatalogEpisode{},
	}, nil
}

func (y *YummyAnimeCatalog) Subtitles(_ context.Context, _ catalog.SubtitleQuery) ([]catalog.SubtitleTrack, error) {
	return nil, nil
}
