package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

var (
	reShikiBBTag     = regexp.MustCompile(`(?i)\[/?(?:character|anime|manga|person|url|spoiler|quote|b|i|u|s|size|color|center|right|left|img)(?:=[^\]]*)?\]`)
	reShikiMultiSp   = regexp.MustCompile(`[ \t]{2,}`)
	reShikiMultiLine = regexp.MustCompile(`\n{3,}`)
)

func formatShikimoriScore(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if f, err := strconv.ParseFloat(trimmed, 64); err == nil && f > 0 {
		return fmt.Sprintf("%.2f", f)
	}
	return trimmed
}

func cleanShikimoriBBCode(raw string) string {
	if raw == "" {
		return ""
	}
	cleaned := strings.ReplaceAll(raw, "\r\n", "\n")
	cleaned = reShikiBBTag.ReplaceAllString(cleaned, "")
	lines := strings.Split(cleaned, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSpace(reShikiMultiSp.ReplaceAllString(line, " "))
	}
	cleaned = strings.Join(lines, "\n")
	cleaned = reShikiMultiLine.ReplaceAllString(cleaned, "\n\n")
	return strings.TrimSpace(cleaned)
}

func resolveItemSeasonWindow(airedOn, releasedOn string, windows []catalog.SeasonWindow) (string, string) {
	names := [4]string{"winter", "spring", "summer", "fall"}
	labels := [4]string{"Зима", "Весна", "Лето", "Осень"}
	byKey := make(map[string]catalog.SeasonWindow, len(windows))
	for _, w := range windows {
		byKey[w.Key] = w
	}

	parseDate := func(raw string) (time.Time, bool) {
		raw = strings.TrimSpace(raw)
		if len(raw) < 10 {
			return time.Time{}, false
		}
		t, err := time.Parse("2006-01-02", raw[:10])
		if err != nil {
			return time.Time{}, false
		}
		return t, true
	}

	snappedKey := func(t time.Time) (int, int) {
		y, m, d := t.Year(), int(t.Month()), t.Day()
		switch {
		case m == 12 && d >= 24:
			return y + 1, 0
		case m == 3 && d >= 26:
			return y, 1
		case m == 6 && d >= 26:
			return y, 2
		case m == 9 && d >= 26:
			return y, 3
		default:
			return y, (m - 1) / 3
		}
	}

	if t, ok := parseDate(airedOn); ok {
		sy, sq := snappedKey(t)
		sKey := fmt.Sprintf("%s_%d", names[sq], sy)
		if w, hit := byKey[sKey]; hit {
			return w.Key, w.Label
		}
		ry, rq := t.Year(), (int(t.Month())-1)/3
		rKey := fmt.Sprintf("%s_%d", names[rq], ry)
		if w, hit := byKey[rKey]; hit {
			return w.Key, w.Label
		}
		if rt, rok := parseDate(releasedOn); rok {
			ey, eq := rt.Year(), (int(rt.Month())-1)/3
			eKey := fmt.Sprintf("%s_%d", names[eq], ey)
			if w, hit := byKey[eKey]; hit {
				return w.Key, w.Label
			}
		}
		return rKey, fmt.Sprintf("%s %d", labels[rq], ry)
	}
	if rt, ok := parseDate(releasedOn); ok {
		ry, rq := rt.Year(), (int(rt.Month())-1)/3
		rKey := fmt.Sprintf("%s_%d", names[rq], ry)
		if w, hit := byKey[rKey]; hit {
			return w.Key, w.Label
		}
		return rKey, fmt.Sprintf("%s %d", labels[rq], ry)
	}
	return "", ""
}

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

func (s *Shikimori) CanSearch(q catalog.SearchQuery) bool {
	return q.Type == "" || q.Type == "all" || q.Type == "anime"
}

func (s *Shikimori) Search(ctx context.Context, q catalog.SearchQuery) ([]catalog.CatalogItem, error) {
	if !s.CanSearch(q) {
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
		score := formatShikimoriScore(a.Score)
		var scoreSources []catalog.CatalogScoreSource
		if score != "" {
			scoreSources = []catalog.CatalogScoreSource{{Source: "shikimori", Label: "Shikimori", Score: score}}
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
			Score:         score,
			ScoreSources:  scoreSources,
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
	var infoErr error
	var roles []shikiRoleRow

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		infoErr = doGetJSON(ctx, s.Client, fmt.Sprintf("%s/api/animes/%s", s.BaseURL, url.PathEscape(idStr)), nil, &info)
	}()
	go func() {
		defer wg.Done()
		_ = doGetJSON(ctx, s.Client, fmt.Sprintf("%s/api/animes/%s/roles", s.BaseURL, url.PathEscape(idStr)), nil, &roles)
	}()
	wg.Wait()

	if infoErr != nil {
		return nil, infoErr
	}

	chars := parseShikimoriRoles(s.BaseURL, roles, 60)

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
	poster := resolveShikimoriAssetURL(s.BaseURL, info.Image.Original)
	score := formatShikimoriScore(info.Score)
	var scoreSources []catalog.CatalogScoreSource
	if score != "" {
		scoreSources = []catalog.CatalogScoreSource{{Source: "shikimori", Label: "Shikimori", Score: score}}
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
			Score:         score,
			ScoreSources:  scoreSources,
			Synopsis:      cleanShikimoriBBCode(info.Desc),
		},
		Characters: chars,
		Episodes:   eps,
	}, nil
}

func resolveShikimoriAssetURL(baseURL, rawPath string) string {
	p := strings.TrimSpace(rawPath)
	if p == "" || strings.Contains(p, "missing_") {
		return ""
	}
	if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
		return catalog.SanitizeHTTPSURL(p)
	}
	return catalog.SanitizeHTTPSURL(strings.TrimRight(baseURL, "/") + p)
}

func parseShikimoriRoles(baseURL string, roles []shikiRoleRow, limit int) []catalog.CatalogCharacter {
	chars := make([]catalog.CatalogCharacter, 0, len(roles))
	for _, r := range roles {
		if r.Character == nil || r.Character.ID == 0 {
			continue
		}
		roleName := "Supporting"
		for _, tag := range r.Roles {
			if strings.EqualFold(tag, "Main") {
				roleName = "Main"
				break
			}
		}
		img := r.Character.Image.Original
		if img == "" {
			img = r.Character.Image.Preview
		}
		avatar := resolveShikimoriAssetURL(baseURL, img)
		name := strings.TrimSpace(r.Character.Russian)
		if name == "" {
			name = strings.TrimSpace(r.Character.Name)
		}
		if name == "" {
			continue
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
	if limit > 0 && len(chars) > limit {
		chars = chars[:limit]
	}
	return chars
}

// FetchShikimoriAnimeRoles fetches Main & Supporting character roles (with RU/EN aliases) for a MAL ID.
func FetchShikimoriAnimeRoles(ctx context.Context, client *http.Client, baseURL string, malID int64) []catalog.CatalogCharacter {
	if malID <= 0 {
		return nil
	}
	if baseURL == "" {
		baseURL = "https://shikimori.io"
	}
	baseURL = strings.TrimRight(baseURL, "/")
	var roles []shikiRoleRow
	if err := doGetJSON(ctx, client, fmt.Sprintf("%s/api/animes/%d/roles", baseURL, malID), map[string]string{
		"User-Agent": "DubDeskStudio/2.0",
	}, &roles); err != nil {
		return nil
	}
	return parseShikimoriRoles(baseURL, roles, 60)
}

// SearchShikimoriAnimeMALID resolves the closest Shikimori/MAL anime ID for candidate EN/RU titles.
func SearchShikimoriAnimeMALID(ctx context.Context, client *http.Client, baseURL, titleEn, titleRu string) int64 {
	if baseURL == "" {
		baseURL = "https://shikimori.io"
	}
	baseURL = strings.TrimRight(baseURL, "/")

	seenQ := make(map[string]struct{})
	var queries []string
	addQ := func(s string) {
		s = strings.TrimSpace(s)
		if len([]rune(s)) < 2 {
			return
		}
		k := strings.ToLower(s)
		if _, ok := seenQ[k]; ok {
			return
		}
		seenQ[k] = struct{}{}
		queries = append(queries, s)
	}
	addQ(titleEn)
	addQ(titleRu)
	if before, _, ok := strings.Cut(titleEn, ":"); ok && len([]rune(strings.TrimSpace(before))) >= 4 {
		addQ(before)
	}
	if before, _, ok := strings.Cut(titleRu, ":"); ok && len([]rune(strings.TrimSpace(before))) >= 4 {
		addQ(before)
	}
	if len(queries) > 3 {
		queries = queries[:3]
	}

	var bestID int64
	bestSim := 0.0
	for _, q := range queries {
		var rows []struct {
			ID      int64  `json:"id"`
			Name    string `json:"name"`
			Russian string `json:"russian"`
		}
		endpoint := fmt.Sprintf("%s/api/animes?search=%s&limit=5", baseURL, url.QueryEscape(q))
		if err := doGetJSON(ctx, client, endpoint, map[string]string{
			"User-Agent": "DubDeskStudio/2.0",
		}, &rows); err != nil {
			continue
		}
		for _, h := range rows {
			sim := 0.0
			if titleEn != "" {
				sim = max(sim, catalog.ComputeTitleSimilarity(titleEn, h.Name), catalog.ComputeTitleSimilarity(titleEn, h.Russian))
			}
			if titleRu != "" {
				sim = max(sim, catalog.ComputeTitleSimilarity(titleRu, h.Russian), catalog.ComputeTitleSimilarity(titleRu, h.Name))
			}
			if sim >= 0.45 && sim > bestSim {
				bestSim = sim
				bestID = h.ID
			}
		}
		if bestSim >= 0.90 {
			break
		}
	}
	return bestID
}

func (s *Shikimori) Subtitles(_ context.Context, _ catalog.SubtitleQuery) ([]catalog.SubtitleTrack, error) {
	return nil, nil
}

// RecentCompletedAnime fetches fully released TV/ONA anime from the given broadcast seasons.
func (s *Shikimori) RecentCompletedAnime(ctx context.Context, seasons []catalog.SeasonWindow, limit int) ([]catalog.CatalogItem, error) {
	if len(seasons) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 24
	}
	fetchLimit := min(50, max(limit+16, 40))
	seasonKeys := make([]string, len(seasons))
	for i, w := range seasons {
		seasonKeys[i] = w.Key
	}
	endpoint := fmt.Sprintf(
		"%s/api/animes?season=%s&status=released&kind=tv,ona&order=popularity&score=7&censored=true&limit=%d",
		s.BaseURL,
		strings.Join(seasonKeys, ","),
		fetchLimit,
	)

	var rows []struct {
		ID         int64  `json:"id"`
		Name       string `json:"name"`
		Russian    string `json:"russian"`
		Score      string `json:"score"`
		Status     string `json:"status"`
		Kind       string `json:"kind"`
		Episodes   int    `json:"episodes"`
		AiredOn    string `json:"aired_on"`
		ReleasedOn string `json:"released_on"`
		Image      struct {
			Original string `json:"original"`
		} `json:"image"`
	}
	if err := doGetJSON(ctx, s.Client, endpoint, map[string]string{"User-Agent": "DubDeskStudio/2.0"}, &rows); err != nil {
		return nil, err
	}

	today := time.Now().UTC().Format("2006-01-02")
	seen := make(map[int64]struct{}, len(rows))
	items := make([]catalog.CatalogItem, 0, min(limit, len(rows)))
	for _, a := range rows {
		if a.ID <= 0 || !strings.EqualFold(a.Status, "released") || a.Episodes < 4 {
			continue
		}
		if a.ReleasedOn == "" || a.ReleasedOn > today {
			continue
		}
		if _, dup := seen[a.ID]; dup {
			continue
		}
		poster := resolveShikimoriAssetURL(s.BaseURL, a.Image.Original)
		if poster == "" {
			continue
		}
		seen[a.ID] = struct{}{}

		year := 0
		if len(a.AiredOn) >= 4 {
			year, _ = strconv.Atoi(a.AiredOn[:4])
		}
		score := formatShikimoriScore(a.Score)
		var scoreSources []catalog.CatalogScoreSource
		if score != "" {
			scoreSources = []catalog.CatalogScoreSource{{Source: "shikimori", Label: "Shikimori", Score: score}}
		}
		seasonKey, seasonLabel := resolveItemSeasonWindow(a.AiredOn, a.ReleasedOn, seasons)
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
			Score:         score,
			ScoreSources:  scoreSources,
			SeasonKey:     seasonKey,
			SeasonLabel:   seasonLabel,
			ReleasedOn:    a.ReleasedOn,
		})
		if len(items) >= limit {
			break
		}
	}
	return items, nil
}

// SeasonalRecommendationService queries Shikimori first and falls back to Jikan for completed seasonal anime.
type SeasonalRecommendationService struct {
	Shikimori *Shikimori
	Jikan     *Jikan
}

// NewSeasonalRecommender wires Shikimori primary + Jikan fallback seasonal recommendations.
func NewSeasonalRecommender(shiki *Shikimori, jikan *Jikan) *SeasonalRecommendationService {
	return &SeasonalRecommendationService{Shikimori: shiki, Jikan: jikan}
}

func (sr *SeasonalRecommendationService) RecentCompletedAnime(ctx context.Context, seasons []catalog.SeasonWindow, limit int) ([]catalog.CatalogItem, error) {
	var shikiErr error
	if sr.Shikimori != nil {
		items, err := sr.Shikimori.RecentCompletedAnime(ctx, seasons, limit)
		if err == nil && len(items) > 0 {
			return items, nil
		}
		shikiErr = err
	}
	if sr.Jikan != nil {
		items, err := sr.Jikan.RecentCompletedAnime(ctx, seasons, limit)
		if err == nil && len(items) > 0 {
			return items, nil
		}
		if shikiErr == nil {
			return nil, err
		}
	}
	return nil, shikiErr
}

// FetchShikimoriAnimeScore fetches the Shikimori rating string for a MAL/Shikimori anime ID.
func FetchShikimoriAnimeScore(ctx context.Context, client *http.Client, baseURL string, malID int64) string {
	if malID <= 0 {
		return ""
	}
	if baseURL == "" {
		baseURL = "https://shikimori.io"
	}
	var info struct {
		Score string `json:"score"`
	}
	endpoint := fmt.Sprintf("%s/api/animes/%d", strings.TrimRight(baseURL, "/"), malID)
	if err := doGetJSON(ctx, client, endpoint, nil, &info); err != nil {
		return ""
	}
	return strings.TrimSpace(info.Score)
}
