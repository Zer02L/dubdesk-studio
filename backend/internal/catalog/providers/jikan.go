package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

// Jikan implements CatalogProvider for Jikan v4 (MyAnimeList REST API).
type Jikan struct {
	BaseURL string
	Client  *http.Client
}

func NewJikan(baseURL string, client *http.Client) *Jikan {
	if baseURL == "" {
		baseURL = "https://api.jikan.moe/v4"
	}
	return &Jikan{BaseURL: strings.TrimRight(baseURL, "/"), Client: client}
}

func (j *Jikan) Name() string { return "jikan" }

func (j *Jikan) CanSearch(q catalog.SearchQuery) bool {
	return q.Type == "" || q.Type == "all" || q.Type == "anime"
}

func (j *Jikan) Search(ctx context.Context, q catalog.SearchQuery) ([]catalog.CatalogItem, error) {
	if !j.CanSearch(q) {
		return nil, nil
	}
	limit := q.Limit
	if limit <= 0 || limit > 25 {
		limit = 16
	}
	endpoint := fmt.Sprintf("%s/top/anime?limit=%d&sfw=true", j.BaseURL, limit)
	if strings.TrimSpace(q.Query) != "" {
		endpoint = fmt.Sprintf("%s/anime?q=%s&limit=%d&sfw=true", j.BaseURL, url.QueryEscape(q.Query), limit)
	}

	var payload struct {
		Data []struct {
			MalID         int64   `json:"mal_id"`
			Title         string  `json:"title"`
			TitleEnglish  string  `json:"title_english"`
			TitleJapanese string  `json:"title_japanese"`
			Year          int     `json:"year"`
			Episodes      int     `json:"episodes"`
			Score         float64 `json:"score"`
			Synopsis      string  `json:"synopsis"`
			Images        struct {
				JPG struct {
					LargeImageURL string `json:"large_image_url"`
					ImageURL      string `json:"image_url"`
				} `json:"jpg"`
			} `json:"images"`
		} `json:"data"`
	}
	if err := doGetJSON(ctx, j.Client, endpoint, nil, &payload); err != nil {
		return nil, err
	}

	items := make([]catalog.CatalogItem, 0, len(payload.Data))
	for _, a := range payload.Data {
		titleEn := a.TitleEnglish
		if titleEn == "" {
			titleEn = a.Title
		}
		poster := a.Images.JPG.LargeImageURL
		if poster == "" {
			poster = a.Images.JPG.ImageURL
		}
		score := ""
		var scoreSources []catalog.CatalogScoreSource
		if a.Score > 0 {
			score = fmt.Sprintf("%.2f", a.Score)
			scoreSources = []catalog.CatalogScoreSource{{Source: "mal", Label: "MAL", Score: score}}
		}
		items = append(items, catalog.CatalogItem{
			ID:            fmt.Sprintf("jikan:%d", a.MalID),
			Provider:      j.Name(),
			MALID:         a.MalID,
			TitleEn:       titleEn,
			TitleRomaji:   a.Title,
			TitleJa:       a.TitleJapanese,
			Type:          "anime",
			Year:          a.Year,
			EpisodesCount: a.Episodes,
			Poster:        poster,
			Score:         score,
			ScoreSources:  scoreSources,
			Synopsis:      a.Synopsis,
		})
	}
	return items, nil
}

// NormalizeJikanCharName converts Jikan's "Last, First" format to "First Last" while keeping both as aliases.
func NormalizeJikanCharName(raw string) (string, []string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if flipped := flipCommaName(trimmed); flipped != "" {
		return flipped, buildCharacterAliases(flipped, trimmed)
	}
	return trimmed, buildCharacterAliases(trimmed)
}

func (j *Jikan) Details(ctx context.Context, externalID string) (*catalog.CatalogDetails, error) {
	idStr := strings.TrimPrefix(externalID, "jikan:")
	var animeResp struct {
		Data struct {
			MalID         int64   `json:"mal_id"`
			Title         string  `json:"title"`
			TitleEnglish  string  `json:"title_english"`
			TitleJapanese string  `json:"title_japanese"`
			Year          int     `json:"year"`
			Episodes      int     `json:"episodes"`
			Score         float64 `json:"score"`
			Synopsis      string  `json:"synopsis"`
			Images        struct {
				JPG struct {
					LargeImageURL string `json:"large_image_url"`
				} `json:"jpg"`
			} `json:"images"`
		} `json:"data"`
	}
	if err := doGetJSON(ctx, j.Client, fmt.Sprintf("%s/anime/%s", j.BaseURL, url.PathEscape(idStr)), nil, &animeResp); err != nil {
		return nil, err
	}

	var charsResp struct {
		Data []struct {
			Role      string `json:"role"`
			Character struct {
				MalID  int64  `json:"mal_id"`
				Name   string `json:"name"`
				Images struct {
					JPG struct {
						ImageURL string `json:"image_url"`
					} `json:"jpg"`
				} `json:"images"`
			} `json:"character"`
		} `json:"data"`
	}
	var epsResp struct {
		Data []struct {
			MalID int    `json:"mal_id"`
			Title string `json:"title"`
			Aired string `json:"aired"`
		} `json:"data"`
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = doGetJSON(ctx, j.Client, fmt.Sprintf("%s/anime/%s/characters", j.BaseURL, url.PathEscape(idStr)), nil, &charsResp)
	}()
	go func() {
		defer wg.Done()
		_ = doGetJSON(ctx, j.Client, fmt.Sprintf("%s/anime/%s/episodes?page=1", j.BaseURL, url.PathEscape(idStr)), nil, &epsResp)
	}()
	wg.Wait()

	chars := make([]catalog.CatalogCharacter, 0, len(charsResp.Data))
	for _, c := range charsResp.Data {
		name, aliases := NormalizeJikanCharName(c.Character.Name)
		if name == "" {
			continue
		}
		role := "Supporting"
		if strings.EqualFold(c.Role, "Main") {
			role = "Main"
		}
		chars = append(chars, catalog.CatalogCharacter{
			ID:      fmt.Sprintf("jikan-char-%d", c.Character.MalID),
			Name:    name,
			Role:    role,
			Aliases: aliases,
			Avatar:  catalog.SanitizeHTTPSURL(c.Character.Images.JPG.ImageURL),
		})
	}
	sort.SliceStable(chars, func(i, j int) bool {
		return chars[i].Role == "Main" && chars[j].Role != "Main"
	})
	if len(chars) > 60 {
		chars = chars[:60]
	}

	eps := make([]catalog.CatalogEpisode, 0, len(epsResp.Data))
	for _, e := range epsResp.Data {
		eps = append(eps, catalog.CatalogEpisode{
			Number:      e.MalID,
			Title:       e.Title,
			Aired:       e.Aired,
			DurationSec: 1440,
		})
	}

	titleEn := animeResp.Data.TitleEnglish
	if titleEn == "" {
		titleEn = animeResp.Data.Title
	}
	score := ""
	var scoreSources []catalog.CatalogScoreSource
	if animeResp.Data.Score > 0 {
		score = fmt.Sprintf("%.2f", animeResp.Data.Score)
		scoreSources = []catalog.CatalogScoreSource{{Source: "mal", Label: "MAL", Score: score}}
	}
	return &catalog.CatalogDetails{
		Item: catalog.CatalogItem{
			ID:            fmt.Sprintf("jikan:%d", animeResp.Data.MalID),
			Provider:      j.Name(),
			MALID:         animeResp.Data.MalID,
			TitleEn:       titleEn,
			TitleRomaji:   animeResp.Data.Title,
			TitleJa:       animeResp.Data.TitleJapanese,
			Type:          "anime",
			Year:          animeResp.Data.Year,
			EpisodesCount: animeResp.Data.Episodes,
			Poster:        animeResp.Data.Images.JPG.LargeImageURL,
			Score:         score,
			ScoreSources:  scoreSources,
			Synopsis:      animeResp.Data.Synopsis,
		},
		Characters: chars,
		Episodes:   eps,
	}, nil
}

func (j *Jikan) Subtitles(_ context.Context, _ catalog.SubtitleQuery) ([]catalog.SubtitleTrack, error) {
	return nil, nil
}

// RecentCompletedAnime queries Jikan seasonal endpoints concurrently and returns completed series.
func (j *Jikan) RecentCompletedAnime(ctx context.Context, seasons []catalog.SeasonWindow, limit int) ([]catalog.CatalogItem, error) {
	if len(seasons) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 24
	}
	type rankedItem struct {
		item    catalog.CatalogItem
		members int
		score   float64
	}
	perWindow := make([][]rankedItem, len(seasons))
	var wg sync.WaitGroup
	for idx, w := range seasons {
		wg.Add(1)
		go func(i int, win catalog.SeasonWindow) {
			defer wg.Done()
			endpoint := fmt.Sprintf("%s/seasons/%d/%s?sfw=true&limit=25", j.BaseURL, win.Year, url.PathEscape(win.Name))
			var payload struct {
				Data []struct {
					MalID         int64   `json:"mal_id"`
					Title         string  `json:"title"`
					TitleEnglish  string  `json:"title_english"`
					TitleJapanese string  `json:"title_japanese"`
					Year          int     `json:"year"`
					Episodes      int     `json:"episodes"`
					Status        string  `json:"status"`
					Score         float64 `json:"score"`
					Members       int     `json:"members"`
					Aired         struct {
						To string `json:"to"`
					} `json:"aired"`
					Images struct {
						JPG struct {
							LargeImageURL string `json:"large_image_url"`
							ImageURL      string `json:"image_url"`
						} `json:"jpg"`
					} `json:"images"`
				} `json:"data"`
			}
			if err := doGetJSON(ctx, j.Client, endpoint, nil, &payload); err != nil {
				return
			}
			out := make([]rankedItem, 0, len(payload.Data))
			for _, a := range payload.Data {
				if a.MalID <= 0 || !strings.EqualFold(a.Status, "Finished Airing") || a.Episodes < 4 || a.Score < 7.0 {
					continue
				}
				poster := a.Images.JPG.LargeImageURL
				if poster == "" {
					poster = a.Images.JPG.ImageURL
				}
				poster = catalog.SanitizeHTTPSURL(poster)
				if poster == "" {
					continue
				}
				titleEn := a.TitleEnglish
				if titleEn == "" {
					titleEn = a.Title
				}
				score := fmt.Sprintf("%.2f", a.Score)
				releasedOn := ""
				if len(a.Aired.To) >= 10 {
					releasedOn = a.Aired.To[:10]
				}
				out = append(out, rankedItem{
					item: catalog.CatalogItem{
						ID:            fmt.Sprintf("jikan:%d", a.MalID),
						Provider:      j.Name(),
						MALID:         a.MalID,
						TitleEn:       titleEn,
						TitleRomaji:   a.Title,
						TitleJa:       a.TitleJapanese,
						Type:          "anime",
						Year:          a.Year,
						EpisodesCount: a.Episodes,
						Poster:        poster,
						Score:         score,
						ScoreSources:  []catalog.CatalogScoreSource{{Source: "mal", Label: "MAL", Score: score}},
						SeasonKey:     win.Key,
						SeasonLabel:   win.Label,
						ReleasedOn:    releasedOn,
					},
					members: a.Members,
					score:   a.Score,
				})
			}
			perWindow[i] = out
		}(idx, w)
	}
	wg.Wait()

	seen := make(map[int64]struct{})
	merged := make([]rankedItem, 0)
	for _, list := range perWindow {
		for _, entry := range list {
			if _, dup := seen[entry.item.MALID]; dup {
				continue
			}
			seen[entry.item.MALID] = struct{}{}
			merged = append(merged, entry)
		}
	}
	sort.SliceStable(merged, func(i, j int) bool {
		if merged[i].members != merged[j].members {
			return merged[i].members > merged[j].members
		}
		return merged[i].score > merged[j].score
	})
	if len(merged) > limit {
		merged = merged[:limit]
	}
	items := make([]catalog.CatalogItem, len(merged))
	for i, entry := range merged {
		items[i] = entry.item
	}
	return items, nil
}
