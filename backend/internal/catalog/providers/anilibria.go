package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"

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

type AniLibriaEpisode struct {
	ID       string  `json:"id"`
	Ordinal  float64 `json:"ordinal"`
	Name     string  `json:"name"`
	Duration float64 `json:"duration"`
	HLS480   string  `json:"hls_480"`
	HLS720   string  `json:"hls_720"`
	HLS1080  string  `json:"hls_1080"`
}

type AniLibriaPoster struct {
	Src       string `json:"src"`
	Preview   string `json:"preview"`
	Optimized struct {
		Src     string `json:"src"`
		Preview string `json:"preview"`
	} `json:"optimized"`
}

type AniLibriaRelease struct {
	ID   int64 `json:"id"`
	Type struct {
		Value       string `json:"value"`
		Description string `json:"description"`
	} `json:"type"`
	Name struct {
		Main        string `json:"main"`
		English     string `json:"english"`
		Alternative string `json:"alternative"`
	} `json:"name"`
	Alias         string             `json:"alias"`
	Year          int                `json:"year"`
	EpisodesTotal int                `json:"episodes_total"`
	Description   string             `json:"description"`
	Poster        AniLibriaPoster    `json:"poster"`
	Episodes      []AniLibriaEpisode `json:"episodes"`
}

func ResolveAniLibriaPoster(hostURL string, p AniLibriaPoster) string {
	path := p.Optimized.Src
	if path == "" {
		path = p.Src
	}
	if path == "" {
		path = p.Preview
	}
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "http") {
		return path
	}
	return strings.TrimRight(hostURL, "/") + path
}

func decodeAniLibriaReleaseList(raw json.RawMessage) ([]AniLibriaRelease, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var list []AniLibriaRelease
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
		return list, nil
	}
	var wrapped struct {
		Data []AniLibriaRelease `json:"data"`
	}
	if err := json.Unmarshal(raw, &wrapped); err != nil {
		return nil, err
	}
	return wrapped.Data, nil
}

// SearchAniLibriaReleases queries AniLibria API v1 releases or catalog listing.
func SearchAniLibriaReleases(ctx context.Context, client *http.Client, baseURL, query string, limit int) ([]AniLibriaRelease, error) {
	if baseURL == "" {
		baseURL = "https://anilibria.top/api/v1"
	}
	baseURL = strings.TrimRight(baseURL, "/")
	if limit <= 0 {
		limit = 15
	}
	endpoint := fmt.Sprintf("%s/anime/catalog/releases?limit=%d", baseURL, limit)
	if clean := strings.TrimSpace(query); clean != "" {
		endpoint = fmt.Sprintf("%s/app/search/releases?query=%s", baseURL, url.QueryEscape(clean))
	}
	rawBytes, _, err := doGetBytes(ctx, client, endpoint, map[string]string{"Accept": "application/json"}, 8*1024*1024)
	if err != nil {
		return nil, err
	}
	return decodeAniLibriaReleaseList(json.RawMessage(rawBytes))
}

// GetAniLibriaReleaseByID fetches a full AniLibria release with episode HLS URLs.
func GetAniLibriaReleaseByID(ctx context.Context, client *http.Client, baseURL string, id int64) (*AniLibriaRelease, error) {
	if baseURL == "" {
		baseURL = "https://anilibria.top/api/v1"
	}
	baseURL = strings.TrimRight(baseURL, "/")
	var rel AniLibriaRelease
	if err := doGetJSON(ctx, client, fmt.Sprintf("%s/anime/releases/%d", baseURL, id), nil, &rel); err != nil {
		return nil, err
	}
	if rel.ID == 0 {
		return nil, fmt.Errorf("anilibria release %d not found", id)
	}
	return &rel, nil
}

var (
	reSeasonRuNum = regexp.MustCompile(`\b([2-9])\s*сезон\b`)
	reSeasonEnNum = regexp.MustCompile(`\bseason\s*([2-9])\b`)
	reSeasonOrd   = regexp.MustCompile(`\b(?:2nd|3rd|4th)\s*season\b`)
	reTrailSeason = regexp.MustCompile(`\s([2-5])$`)
)

// FindMatchingAniLibriaRelease matches the closest AniLibria release for candidate titles/year/season.
func FindMatchingAniLibriaRelease(ctx context.Context, client *http.Client, baseURL string, titleEn, titleRu string, year, season int, isMovie bool) *AniLibriaRelease {
	titleEn = strings.TrimSpace(titleEn)
	titleRu = strings.TrimSpace(titleRu)
	if titleEn == "" && titleRu == "" {
		return nil
	}
	if season <= 0 {
		season = 1
	}

	queries := make([]string, 0, 3)
	seenQ := make(map[string]struct{})
	addQuery := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		k := strings.ToLower(s)
		if _, ok := seenQ[k]; ok {
			return
		}
		seenQ[k] = struct{}{}
		queries = append(queries, s)
	}
	addQuery(titleRu)
	addQuery(titleEn)
	if before, _, ok := strings.Cut(titleEn, ":"); ok && len([]rune(strings.TrimSpace(before))) >= 4 {
		addQuery(before)
	}
	if before, _, ok := strings.Cut(titleRu, ":"); ok && len([]rune(strings.TrimSpace(before))) >= 4 {
		addQuery(before)
	}
	if len(queries) > 3 {
		queries = queries[:3]
	}

	byID := make(map[int64]AniLibriaRelease)
	perQuery := make([][]AniLibriaRelease, len(queries))
	var wg sync.WaitGroup
	for idx, q := range queries {
		wg.Add(1)
		go func(i int, query string) {
			defer wg.Done()
			list, err := SearchAniLibriaReleases(ctx, client, baseURL, query, 15)
			if err != nil {
				return
			}
			perQuery[i] = list
		}(idx, q)
	}
	wg.Wait()
	for _, list := range perQuery {
		for _, rel := range list {
			if rel.ID > 0 {
				if _, ok := byID[rel.ID]; !ok {
					byID[rel.ID] = rel
				}
			}
		}
	}

	var best *AniLibriaRelease
	bestScore := 0.0
	for _, rel := range byID {
		candidates := []string{rel.Name.Main, rel.Name.English, rel.Name.Alternative}
		sim := 0.0
		for _, c := range candidates {
			if strings.TrimSpace(c) == "" {
				continue
			}
			if titleRu != "" {
				sim = max(sim, catalog.ComputeTitleSimilarity(titleRu, c))
			}
			if titleEn != "" {
				sim = max(sim, catalog.ComputeTitleSimilarity(titleEn, c))
			}
		}
		if sim < 0.45 {
			continue
		}

		score := sim * 100
		relType := strings.ToUpper(strings.TrimSpace(rel.Type.Value))
		combinedNames := catalog.NormalizeTitle(strings.Join(candidates, " "))

		if isMovie {
			if relType == "MOVIE" {
				score += 15
			}
		} else {
			if relType == "TV" || relType == "ONA" {
				score += 12
			}
			if relType == "MOVIE" || relType == "OVA" || relType == "SPECIAL" {
				score -= 22
			}
		}

		hasSeasonNum := strings.Contains(combinedNames, fmt.Sprintf("%d сезон", season)) ||
			strings.Contains(combinedNames, fmt.Sprintf("season %d", season)) ||
			strings.Contains(combinedNames, fmt.Sprintf("part %d", season))
		normMain := catalog.NormalizeTitle(rel.Name.Main)
		hasOtherSeason := season == 1 && (reSeasonRuNum.MatchString(combinedNames) ||
			reSeasonEnNum.MatchString(combinedNames) ||
			reSeasonOrd.MatchString(combinedNames) ||
			reTrailSeason.MatchString(normMain))

		if season > 1 && hasSeasonNum {
			score += 25
		}
		if hasOtherSeason {
			score -= 35
		}
		if year > 0 && rel.Year > 0 && math.Abs(float64(year-rel.Year)) <= 1 {
			score += 10
		}
		if score > bestScore {
			bestScore = score
			relCopy := rel
			best = &relCopy
		}
	}
	if best == nil {
		return nil
	}
	full, err := GetAniLibriaReleaseByID(ctx, client, baseURL, best.ID)
	if err != nil {
		return best
	}
	return full
}

func (a *AniLibria) CanSearch(q catalog.SearchQuery) bool {
	return (q.Type == "" || q.Type == "all" || q.Type == "anime" || q.Type == "movie") &&
		strings.TrimSpace(q.Query) != ""
}

func (a *AniLibria) Search(ctx context.Context, q catalog.SearchQuery) ([]catalog.CatalogItem, error) {
	if q.Type != "" && q.Type != "all" && q.Type != "anime" && q.Type != "movie" {
		return nil, nil
	}
	raw, err := SearchAniLibriaReleases(ctx, a.Client, a.BaseURL, q.Query, q.Limit)
	if err != nil {
		return nil, err
	}

	items := make([]catalog.CatalogItem, 0, len(raw))
	for _, r := range raw {
		mediaType := "anime"
		if strings.EqualFold(r.Type.Value, "MOVIE") {
			mediaType = "movie"
		}
		if q.Type == "movie" && mediaType != "movie" {
			continue
		}
		poster := ResolveAniLibriaPoster(a.HostURL, r.Poster)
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
			Type:          mediaType,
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
	var rel AniLibriaRelease
	if err := doGetJSON(ctx, a.Client, fmt.Sprintf("%s/anime/releases/%s", a.BaseURL, url.PathEscape(idStr)), nil, &rel); err != nil {
		return nil, err
	}

	poster := ResolveAniLibriaPoster(a.HostURL, rel.Poster)
	eps := make([]catalog.CatalogEpisode, 0, len(rel.Episodes))
	for _, ep := range rel.Episodes {
		num := int(math.Round(ep.Ordinal))
		if num <= 0 || math.Abs(ep.Ordinal-float64(num)) > 0.01 {
			continue
		}
		hls := ep.HLS1080
		if hls == "" {
			hls = ep.HLS720
		}
		if hls == "" {
			hls = ep.HLS480
		}
		title := strings.TrimSpace(ep.Name)
		if title == "" {
			title = fmt.Sprintf("Серия %d", num)
		}
		eps = append(eps, catalog.CatalogEpisode{
			Number:      num,
			Title:       title,
			DurationSec: int(math.Round(ep.Duration)),
			HLSURL:      hls,
			HLS1080URL:  ep.HLS1080,
			HLS720URL:   ep.HLS720,
		})
	}
	mediaType := "anime"
	if strings.EqualFold(rel.Type.Value, "MOVIE") {
		mediaType = "movie"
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
			Type:          mediaType,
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
