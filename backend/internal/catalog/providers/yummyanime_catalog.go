package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

// YummyAnimeCatalog queries api.yani.tv for Russian anime catalog search with MAL IDs.
type YummyAnimeCatalog struct {
	BaseURL string
	Client  *http.Client
}

func NewYummyAnimeCatalog(baseURL string, client *http.Client) *YummyAnimeCatalog {
	if baseURL == "" {
		baseURL = "https://api.yani.tv"
	}
	return &YummyAnimeCatalog{BaseURL: strings.TrimRight(baseURL, "/"), Client: client}
}

func (y *YummyAnimeCatalog) Name() string { return "yummyanime" }

type yaniAnimeItem struct {
	AnimeID int64  `json:"anime_id"`
	Title   string `json:"title"`
	Year    int    `json:"year"`
	Type    struct {
		Shortname string `json:"shortname"`
	} `json:"type"`
	Poster struct {
		Medium string `json:"medium"`
		Big    string `json:"big"`
	} `json:"poster"`
	Rating struct {
		Average float64 `json:"average"`
	} `json:"rating"`
	Description string `json:"description"`
	RemoteIDs   struct {
		MyAnimeListID int64 `json:"myanimelist_id"`
	} `json:"remote_ids"`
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
	endpoint := fmt.Sprintf("%s/search?q=%s&limit=%d", y.BaseURL, url.QueryEscape(clean), limit)
	var payload struct {
		Response []yaniAnimeItem `json:"response"`
	}
	if err := doGetJSON(ctx, y.Client, endpoint, nil, &payload); err != nil {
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
		score := ""
		var scoreSources []catalog.CatalogScoreSource
		if a.Rating.Average > 0 {
			score = fmt.Sprintf("%.1f", a.Rating.Average)
			scoreSources = []catalog.CatalogScoreSource{{Source: "yummyanime", Label: "YummyAnime", Score: score}}
		}
		known := catalog.KnownMALToIMDb[malID]
		titleEn := known.TitleEn
		if titleEn == "" {
			titleEn = titleRu
		}
		itemID := fmt.Sprintf("yummyanime:%d", a.AnimeID)
		items = append(items, catalog.CatalogItem{
			ID:           itemID,
			Provider:     y.Name(),
			MALID:        malID,
			IMDbID:       known.IMDbID,
			TitleEn:      titleEn,
			TitleRu:      titleRu,
			Type:         mediaType,
			Year:         a.Year,
			Poster:       poster,
			Score:        score,
			ScoreSources: scoreSources,
			Synopsis:     a.Description,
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
	if err := doGetJSON(ctx, y.Client, fmt.Sprintf("%s/anime/%s", y.BaseURL, url.PathEscape(idStr)), nil, &payload); err != nil {
		return nil, err
	}
	if payload.Response == nil {
		return nil, fmt.Errorf("yummyanime %s not found", idStr)
	}
	a := payload.Response
	titleRu := strings.TrimSpace(a.Title)
	malID := a.RemoteIDs.MyAnimeListID
	known := catalog.KnownMALToIMDb[malID]
	titleEn := known.TitleEn
	if titleEn == "" {
		titleEn = titleRu
	}
	poster := catalog.SanitizeHTTPSURL(a.Poster.Big)
	if poster == "" {
		poster = catalog.SanitizeHTTPSURL(a.Poster.Medium)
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
			ID:           externalID,
			Provider:     y.Name(),
			MALID:        malID,
			IMDbID:       known.IMDbID,
			TitleEn:      titleEn,
			TitleRu:      titleRu,
			Type:         mediaType,
			Year:         a.Year,
			Poster:       poster,
			Score:        score,
			ScoreSources: scoreSources,
			Synopsis:     a.Description,
		},
		Characters: []catalog.CatalogCharacter{},
		Episodes:   []catalog.CatalogEpisode{},
	}, nil
}

func (y *YummyAnimeCatalog) Subtitles(_ context.Context, _ catalog.SubtitleQuery) ([]catalog.SubtitleTrack, error) {
	return nil, nil
}
