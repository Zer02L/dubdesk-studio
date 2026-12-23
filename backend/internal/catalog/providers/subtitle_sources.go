package providers

import (
	"context"
	"fmt"
	"html"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

const browserSubUserAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36"

var (
	reOfficialFansub  = regexp.MustCompile(`(?i)crunchyroll|subsplease|erai|wakanim|netflix|hidive`)
	reRuFansubGroup   = regexp.MustCompile(`(?i)anilibria|crunchyroll|subsplease|erai|horrible|animedia|studioband|wakanim|netflix|kazoku|anirise|medusa|sovetromantica`)
	reSubBatchBlock   = regexp.MustCompile(`(?i)\b(?:batch|complete|pack|trailer|pv|promo|preview)\b`)
	reSubCatLink      = regexp.MustCompile(`href="(subs/[^"]+\.html)"[^>]*>([^<]+)<`)
	reSubCatSrtLink   = regexp.MustCompile(`href="(/subs/[^"]+\.srt)"`)
	reSubCatLangSuf   = regexp.MustCompile(`(?i)[-_][a-z]{2}(?:-[a-z]{2})?\.srt$`)
	reSubtitleFileExt = regexp.MustCompile(`(?i)\.(srt|ass|ssa|vtt|sub)$`)
	reSubRuFilename   = regexp.MustCompile(`(?i)(?:^|[-_.\[( ])(?:ru|rus|russian|рус|русск)(?:[-_.)\] ]|$)`)
	reSubEnFilename   = regexp.MustCompile(`(?i)(?:^|[-_.\[( ])(?:en|eng|english|англ)(?:[-_.)\] ]|$)`)
	reAnime365NonMain = regexp.MustCompile(`(?i)(?:mini\s*anime|chibi|special|\bova\b|\bona\b|●●)`)
	reSubf2mTitleLink = regexp.MustCompile(`(?i)href=['"](/subtitles/[a-z0-9-]+)['"][^>]*>([^<]+)<`)
	reSubf2mItemStart = regexp.MustCompile(`(?i)<li\s+class=['"]item\b[^>]*>`)
	reSubf2mItemHref  = regexp.MustCompile(`(?i)href=['"](/subtitles/[^'"]+/(?:russian|english)/\d+)['"]`)
	reSubf2mScrollUL  = regexp.MustCompile(`(?is)<ul\s+class=['"]scrolllist['"][^>]*>(.*?)</ul>`)
	reSubf2mLI        = regexp.MustCompile(`(?is)<li[^>]*>(.*?)</li>`)
	reSubf2mAssHint   = regexp.MustCompile(`(?i)(?:\.ass\b|\bssa\b|crunchyroll|subsplease|erai|mugi|mtbb|gnp|chihiro|commie|kaleido|lostyears|9volt)`)
	reSubf2mSeasonNum = regexp.MustCompile(`(?i)(?:\bseason[\s-]*(\d+)\b|\b(\d+)(?:st|nd|rd|th)[\s-]*season\b)`)
	reSubf2mMovieWord = regexp.MustCompile(`(?i)\b(?:movie|compilation|recap|film)\b`)
	reSubf2mPackHint  = regexp.MustCompile(`(?i)(?:complete|batch|pack|full\s*season|\b0?1\s*[-–]\s*\d{2}\b|\be0?1\s*[-–]\s*e?\d{2}\b)`)
	reYifyRow         = regexp.MustCompile(`(?is)<tr[^>]*data-id="(\d+)"[^>]*>(.*?)</tr>`)
	reYifyLang        = regexp.MustCompile(`(?is)<span\s+class="sub-lang">([^<]+)</span>`)
	reYifyRating      = regexp.MustCompile(`(?is)<span\s+class="label[^"]*">(-?\d+)</span>`)
	reYifyHref        = regexp.MustCompile(`(?i)href="(/subtitles/([^"]+))"`)
	reYifyRelease     = regexp.MustCompile(`(?is)<span\s+class="text-muted">subtitle</span>\s*([^<]+)`)
	reHTMLTagStrip    = regexp.MustCompile(`<[^>]+>`)
)

type anime365SeriesData struct {
	ID            int64 `json:"id"`
	MyAnimeListID int64 `json:"myAnimeListId"`
	Titles        struct {
		Ru     string `json:"ru"`
		Romaji string `json:"romaji"`
		En     string `json:"en"`
	} `json:"titles"`
	Episodes []struct {
		ID          int64  `json:"id"`
		EpisodeInt  int    `json:"episodeInt"`
		EpisodeType string `json:"episodeType"`
	} `json:"episodes"`
}

type cachedAnime365Series struct {
	baseURL   string
	data      []anime365SeriesData
	expiresAt time.Time
}

type anime365SeriesCache struct {
	mu      sync.Mutex
	entries map[int64]cachedAnime365Series
}

func newAnime365SeriesCache() *anime365SeriesCache {
	return &anime365SeriesCache{entries: make(map[int64]cachedAnime365Series)}
}

func (c *anime365SeriesCache) get(malID int64) (string, []anime365SeriesData, bool) {
	if c == nil {
		return "", nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[malID]
	if !ok || !time.Now().Before(e.expiresAt) {
		return "", nil, false
	}
	return e.baseURL, e.data, true
}

func (c *anime365SeriesCache) set(malID int64, baseURL string, data []anime365SeriesData) {
	if c == nil || malID <= 0 || len(data) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= 64 {
		clear(c.entries)
	}
	c.entries[malID] = cachedAnime365Series{
		baseURL:   baseURL,
		data:      data,
		expiresAt: time.Now().Add(15 * time.Minute),
	}
}

// FetchAnime365Subtitles queries Anime365 mirrors concurrently for official & fansub ASS files by MAL ID.
func FetchAnime365Subtitles(ctx context.Context, client *http.Client, baseURL string, malID int64, episode int) ([]rankedSubTrack, error) {
	return fetchAnime365SubtitlesWithCache(ctx, client, nil, baseURL, malID, episode)
}

func fetchAnime365SubtitlesWithCache(ctx context.Context, client *http.Client, cache *anime365SeriesCache, baseURL string, malID int64, episode int) ([]rankedSubTrack, error) {
	tracks, _, err := fetchAnime365SubtitlesDetailed(ctx, client, cache, baseURL, malID, episode)
	return tracks, err
}

func fetchAnime365SubtitlesDetailed(ctx context.Context, client *http.Client, cache *anime365SeriesCache, baseURL string, malID int64, episode int) ([]rankedSubTrack, []string, error) {
	if malID <= 0 {
		return nil, nil, nil
	}
	mirrors := []string{
		"https://smotret-anime.co",
		"https://smotret-anime.com",
		"https://smotret-anime.ru",
		"https://anime-365.ru",
	}
	if strings.TrimSpace(baseURL) != "" {
		mirrors = []string{strings.TrimRight(strings.TrimSpace(baseURL), "/")}
	} else if cachedBase, cachedData, ok := cache.get(malID); ok {
		cacheCtx, cacheCancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		tracks, resolvedTitles, err := fetchAnime365EpisodeFromSeries(cacheCtx, client, cachedBase, malID, episode, cachedData)
		cacheCancel()
		if err == nil && len(tracks) > 0 {
			return tracks, resolvedTitles, nil
		}
		filtered := make([]string, 0, len(mirrors))
		for _, m := range mirrors {
			if !strings.EqualFold(strings.TrimRight(m, "/"), strings.TrimRight(cachedBase, "/")) {
				filtered = append(filtered, m)
			}
		}
		if len(filtered) > 0 {
			mirrors = filtered
		}
	}

	if len(mirrors) == 1 {
		return fetchAnime365FromBase(ctx, client, cache, mirrors[0], malID, episode)
	}

	type mirrorRes struct {
		tracks         []rankedSubTrack
		resolvedTitles []string
		err            error
	}
	raceCtx, cancelRace := context.WithCancel(ctx)
	defer cancelRace()
	resCh := make(chan mirrorRes, len(mirrors))
	var wg sync.WaitGroup
	for _, mirror := range mirrors {
		wg.Add(1)
		go func(m string) {
			defer wg.Done()
			mCtx, mCancel := context.WithTimeout(raceCtx, 4500*time.Millisecond)
			defer mCancel()
			tracks, resolvedTitles, err := fetchAnime365FromBase(mCtx, client, cache, m, malID, episode)
			resCh <- mirrorRes{tracks: tracks, resolvedTitles: resolvedTitles, err: err}
		}(mirror)
	}
	go func() {
		wg.Wait()
		close(resCh)
	}()

	var lastErr error
	for res := range resCh {
		if res.err == nil && len(res.tracks) > 0 {
			cancelRace()
			return res.tracks, res.resolvedTitles, nil
		}
		if res.err != nil {
			lastErr = res.err
		}
	}
	return nil, nil, lastErr
}

func fetchAnime365FromBase(ctx context.Context, client *http.Client, cache *anime365SeriesCache, baseURL string, malID int64, episode int) ([]rankedSubTrack, []string, error) {
	var seriesResp struct {
		Data []anime365SeriesData `json:"data"`
	}
	if err := doGetJSON(ctx, client, fmt.Sprintf("%s/api/series?myAnimeListId=%d", baseURL, malID), map[string]string{"User-Agent": "DubDeskStudio/2.0"}, &seriesResp); err != nil {
		return nil, nil, err
	}
	if len(seriesResp.Data) == 0 {
		return nil, nil, nil
	}
	tracks, resolvedTitles, err := fetchAnime365EpisodeFromSeries(ctx, client, baseURL, malID, episode, seriesResp.Data)
	// Cache only after /api/episodes succeeds so slow/hanging mirrors never poison subsequent episodes.
	if err == nil && len(tracks) > 0 && cache != nil {
		cache.set(malID, baseURL, seriesResp.Data)
	}
	return tracks, resolvedTitles, err
}

func fetchAnime365ByTitleWithCache(ctx context.Context, client *http.Client, cache *anime365SeriesCache, titles []string, season, episode int) ([]rankedSubTrack, []string, error) {
	queries := dedupeNonEmptyTitles(titles, 2)
	if len(queries) == 0 {
		return nil, nil, nil
	}
	searchCtx, cancel := context.WithTimeout(ctx, 4000*time.Millisecond)
	defer cancel()

	bases := []string{"https://smotret-anime.co", "https://smotret-anime.com"}
	var lastErr error
	for _, baseURL := range bases {
		for _, q := range queries {
			var seriesResp struct {
				Data []anime365SeriesData `json:"data"`
			}
			endpoint := fmt.Sprintf("%s/api/series?query=%s", baseURL, url.QueryEscape(q))
			if err := doGetJSON(searchCtx, client, endpoint, map[string]string{"User-Agent": "DubDeskStudio/2.0"}, &seriesResp); err != nil {
				lastErr = err
				break
			}
			bestIdx := -1
			bestScore := 0.0
			for i, item := range seriesResp.Data {
				combined := strings.TrimSpace(item.Titles.En + " " + item.Titles.Romaji + " " + item.Titles.Ru)
				if combined == "" {
					continue
				}
				if season > 0 && HasWrongSeasonMarker(combined, season) {
					continue
				}
				sim := 0.0
				for _, target := range titles {
					for _, cand := range []string{item.Titles.En, item.Titles.Romaji, item.Titles.Ru} {
						if cand != "" {
							sim = max(sim, catalog.ComputeTitleSimilarity(target, cand))
						}
					}
				}
				if sim < 0.55 {
					continue
				}
				score := sim
				if season <= 1 && reAnime365NonMain.MatchString(combined) {
					score -= 0.25
				}
				for _, ep := range item.Episodes {
					if ep.EpisodeInt == episode && strings.EqualFold(ep.EpisodeType, "tv") {
						score += 0.1
						break
					}
				}
				if score > bestScore {
					bestScore = score
					bestIdx = i
				}
			}
			if bestIdx < 0 {
				continue
			}
			matched := seriesResp.Data[bestIdx]
			tracks, resolvedTitles, err := fetchAnime365EpisodeFromSeries(searchCtx, client, baseURL, matched.MyAnimeListID, episode, []anime365SeriesData{matched})
			if err == nil && len(tracks) > 0 {
				if cache != nil && matched.MyAnimeListID > 0 {
					cache.set(matched.MyAnimeListID, baseURL, []anime365SeriesData{matched})
				}
				return tracks, resolvedTitles, nil
			}
			if err != nil {
				lastErr = err
			}
		}
	}
	return nil, nil, lastErr
}

func fetchAnime365EpisodeFromSeries(ctx context.Context, client *http.Client, baseURL string, malID int64, episode int, seriesData []anime365SeriesData) ([]rankedSubTrack, []string, error) {
	epTypePriority := func(raw string) int {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "tv":
			return 0
		case "ona":
			return 1
		case "ova":
			return 2
		case "movie":
			return 3
		case "preview", "special":
			return 9
		default:
			return 4
		}
	}

	var targetEpID int64
	bestPrio := 99
	baseName := ""
	var matchedSeries *anime365SeriesData
	for idx := range seriesData {
		series := &seriesData[idx]
		for _, ep := range series.Episodes {
			if ep.EpisodeInt != episode {
				continue
			}
			p := epTypePriority(ep.EpisodeType)
			if p < bestPrio {
				bestPrio = p
				targetEpID = ep.ID
				matchedSeries = series
				baseName = series.Titles.En
				if baseName == "" {
					baseName = series.Titles.Romaji
				}
			}
		}
	}
	if targetEpID == 0 || bestPrio >= 9 {
		return nil, nil, nil
	}

	var resolvedTitles []string
	if matchedSeries != nil {
		for _, t := range []string{matchedSeries.Titles.En, matchedSeries.Titles.Romaji, matchedSeries.Titles.Ru} {
			if trimmed := strings.TrimSpace(t); trimmed != "" {
				resolvedTitles = append(resolvedTitles, trimmed)
			}
		}
	}

	var epResp struct {
		Data struct {
			Translations []struct {
				ID             int64  `json:"id"`
				Type           string `json:"type"`
				TypeKind       string `json:"typeKind"`
				TypeLang       string `json:"typeLang"`
				IsActive       *int   `json:"isActive"`
				Priority       int    `json:"priority"`
				QualityType    string `json:"qualityType"`
				Height         int    `json:"height"`
				AuthorsSummary string `json:"authorsSummary"`
			} `json:"translations"`
		} `json:"data"`
	}
	if err := doGetJSON(ctx, client, fmt.Sprintf("%s/api/episodes/%d", baseURL, targetEpID), map[string]string{"User-Agent": "DubDeskStudio/2.0"}, &epResp); err != nil {
		return nil, resolvedTitles, err
	}

	if baseName == "" {
		baseName = fmt.Sprintf("MAL%d", malID)
	}
	dlHost := baseURL
	if strings.Contains(dlHost, "smotret-anime.com") {
		dlHost = "https://smotret-anime.co"
	}
	paddedEp := fmt.Sprintf("%02d", episode)

	var out []rankedSubTrack
	for _, tr := range epResp.Data.Translations {
		if tr.IsActive != nil && *tr.IsActive == 0 {
			continue
		}
		if tr.TypeKind != "sub" && tr.Type != "subRu" && tr.Type != "subEn" && tr.Type != "subJa" {
			continue
		}
		lang := ""
		switch {
		case tr.Type == "subRu" || tr.TypeLang == "ru":
			lang = "ru"
		case tr.Type == "subEn" || tr.TypeLang == "en":
			lang = "en"
		case tr.Type == "subJa" || tr.TypeLang == "ja":
			lang = "ja"
		default:
			continue
		}
		author := strings.TrimSpace(tr.AuthorsSummary)
		if author == "" {
			author = "Fansub"
		}
		authorLower := strings.ToLower(author)
		qScore := 72
		if reRuFansubGroup.MatchString(author) {
			qScore = 88
		}
		if reOfficialFansub.MatchString(author) {
			qScore = 92
		}
		if strings.Contains(authorLower, "crunchyroll") {
			qScore = 105
		}
		if strings.EqualFold(tr.QualityType, "bd") {
			qScore += 6
		}
		if strings.Contains(authorLower, "yakusub") || strings.Contains(authorLower, "9volt") || strings.Contains(authorLower, "lostyears") {
			qScore += 6
		}
		if tr.Priority >= 114000 {
			qScore += 4
		}
		if tr.Height >= 1080 {
			qScore += 8
		}
		code, label, prio := normalizeSubtitleLangInfo(lang)
		out = append(out, rankedSubTrack{
			priority:     prio,
			qualityScore: qScore,
			exactIDMatch: true,
			track: catalog.SubtitleTrack{
				ID:        fmt.Sprintf("a365-%d", tr.ID),
				Lang:      code,
				LangLabel: label,
				URL:       fmt.Sprintf("%s/episodeTranslations/%d.ass?willcache", dlHost, tr.ID),
				Filename:  fmt.Sprintf("%s - E%s [%s] (%s).ass", baseName, paddedEp, author, strings.ToUpper(lang)),
				Source:    fmt.Sprintf("Anime365 · ASS · %s", author),
				Format:    "ASS",
			},
		})
	}
	return out, resolvedTitles, nil
}

// FetchSubtitleCatFallback searches subtitlecat.com for fallback RU/EN SRT subtitles.
func FetchSubtitleCatFallback(ctx context.Context, client *http.Client, title string, season, episode int, isMovie bool) []rankedSubTrack {
	scCtx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
	defer cancel()
	clean := strings.Join(strings.Fields(reTitleCleanPunct.ReplaceAllString(title, " ")), " ")
	if len([]rune(clean)) < 3 {
		return nil
	}
	sPad := fmt.Sprintf("%02d", season)
	ePad := fmt.Sprintf("%02d", episode)
	queries := []string{fmt.Sprintf("%s S%sE%s", clean, sPad, ePad), fmt.Sprintf("%s %s", clean, ePad)}
	if isMovie {
		queries = []string{clean}
	}

	seExactRe := regexp.MustCompile(fmt.Sprintf(`(?i)\bs0?%de0?%d(?:$|[^\d])`, season, episode))
	epTokenRe := regexp.MustCompile(fmt.Sprintf(`(?i)(?:^|[\s._\-\[])(?:e|ep\.?\s*)?0?%d(?:[\s._\-\]]|$)`, episode))

	seenHref := make(map[string]struct{})
	type pageMatch struct {
		href string
		text string
	}
	var matches []pageMatch

	for _, q := range queries {
		body, err := doGetText(scCtx, client, "https://www.subtitlecat.com/index.php?search="+url.QueryEscape(q), map[string]string{"User-Agent": "Mozilla/5.0"})
		if err != nil || body == "" {
			continue
		}
		for _, m := range reSubCatLink.FindAllStringSubmatch(body, -1) {
			href := m[1]
			text := strings.TrimSpace(m[2])
			if _, dup := seenHref[href]; dup {
				continue
			}
			lower := strings.ToLower(text)
			if reSubBatchBlock.MatchString(lower) {
				continue
			}
			if isMovie {
				if catalog.ComputeTitleSimilarity(clean, text) >= 0.45 {
					seenHref[href] = struct{}{}
					matches = append(matches, pageMatch{href: href, text: text})
					if len(matches) >= 2 {
						break
					}
				}
				continue
			}
			cleanedLower := reTechTokens.ReplaceAllString(reYearTag.ReplaceAllString(lower, " "), " ")
			epMatch := strings.Contains(lower, "s"+sPad+"e"+ePad) ||
				seExactRe.MatchString(lower) ||
				epTokenRe.MatchString(cleanedLower)
			if epMatch && catalog.ComputeTitleSimilarity(clean, text) >= 0.42 {
				seenHref[href] = struct{}{}
				matches = append(matches, pageMatch{href: href, text: text})
				if len(matches) >= 2 {
					break
				}
			}
		}
		if len(matches) >= 2 {
			break
		}
	}

	perMatch := make([][]rankedSubTrack, len(matches))
	var wg sync.WaitGroup
	for idx, match := range matches {
		wg.Add(1)
		go func(i int, pm pageMatch) {
			defer wg.Done()
			pageHTML, err := doGetText(scCtx, client, "https://www.subtitlecat.com/"+pm.href, map[string]string{"User-Agent": "Mozilla/5.0"})
			if err != nil || pageHTML == "" {
				return
			}
			var found []rankedSubTrack
			for _, m := range reSubCatSrtLink.FindAllStringSubmatch(pageHTML, -1) {
				rel := m[1]
				lowerRel := strings.ToLower(rel)
				isRu := strings.HasSuffix(lowerRel, "-ru.srt") || strings.HasSuffix(lowerRel, "_ru.srt")
				isEn := strings.HasSuffix(lowerRel, "-en.srt") || strings.HasSuffix(lowerRel, "_en.srt") || (!isRu && !reSubCatLangSuf.MatchString(lowerRel))
				if !isRu && !isEn {
					continue
				}
				lang := "en"
				qScore := 28
				if isRu {
					lang = "ru"
					qScore = 34
				}
				code, label, prio := normalizeSubtitleLangInfo(lang)
				found = append(found, rankedSubTrack{
					priority:     prio,
					qualityScore: qScore,
					track: catalog.SubtitleTrack{
						ID:        fmt.Sprintf("subcat-%s-%d-%d", lang, i, len(found)),
						Lang:      code,
						LangLabel: label,
						URL:       "https://www.subtitlecat.com" + rel,
						Filename:  fmt.Sprintf("%s (%s).srt", pm.text, strings.ToUpper(lang)),
						Source:    "SubtitleCat · SRT",
						Format:    "SRT",
					},
				})
			}
			perMatch[i] = found
		}(idx, match)
	}
	wg.Wait()
	var results []rankedSubTrack
	for _, list := range perMatch {
		results = append(results, list...)
	}
	return results
}

type osRestRow struct {
	IDSubtitleFile  string `json:"IDSubtitleFile"`
	SubFileName     string `json:"SubFileName"`
	SubFormat       string `json:"SubFormat"`
	SubDownloadsCnt int    `json:"SubDownloadsCnt,string"`
	SubDownloadLink string `json:"SubDownloadLink"`
	ISO639          string `json:"ISO639"`
	SubLanguageID   string `json:"SubLanguageID"`
	SeriesSeason    int    `json:"SeriesSeason,string"`
	SeriesEpisode   int    `json:"SeriesEpisode,string"`
	MovieName       string `json:"MovieName"`
}

type osRestCandidate struct {
	fileKey        string
	idSubtitleFile string
	ranked         rankedSubTrack
}

func fetchOpenSubtitlesRest(
	ctx context.Context,
	client *http.Client,
	pathSuffix, expectedLang, cleanTitle, imdbID string,
	season, episode int,
	exactEpRe *regexp.Regexp,
	strictTitle bool,
) []osRestCandidate {
	var rows []osRestRow
	if err := doGetJSON(ctx, client, "https://rest.opensubtitles.org/search/"+pathSuffix, map[string]string{
		"User-Agent": "TemporaryUserAgent",
		"Accept":     "application/json",
	}, &rows); err != nil {
		return nil
	}

	var out []osRestCandidate
	for _, row := range rows {
		dlURL := catalog.SanitizeHTTPSURL(row.SubDownloadLink)
		if dlURL == "" {
			continue
		}
		dlURL = rewriteOpenSubtitlesDownloadURL(dlURL, row.IDSubtitleFile)
		if (episode > 0 && row.SeriesEpisode > 0 && row.SeriesEpisode != episode) || (episode == 0 && row.SeriesEpisode > 0) {
			continue
		}
		if (season > 0 && row.SeriesSeason > 0 && row.SeriesSeason != season) || (season == 0 && row.SeriesSeason > 0) {
			continue
		}
		if strictTitle && cleanTitle != "" {
			if catalog.ComputeTitleSimilarity(cleanTitle, row.MovieName+" "+row.SubFileName) < 0.35 {
				continue
			}
		}
		fmtLower := strings.ToLower(row.SubFormat)
		if fmtLower != "" && fmtLower != "srt" && fmtLower != "ass" && fmtLower != "ssa" && fmtLower != "vtt" && fmtLower != "sub" {
			continue
		}
		filename := strings.TrimSpace(row.SubFileName)
		if filename == "" {
			ext := fmtLower
			if ext == "" {
				ext = "srt"
			}
			filename = fmt.Sprintf("%s_S%02dE%02d_%s.%s", imdbID, season, episode, expectedLang, ext)
		}
		if reSubBatchBlock.MatchString(filename) {
			continue
		}

		langRaw := row.ISO639
		if langRaw == "" {
			langRaw = row.SubLanguageID
		}
		if langRaw == "" {
			langRaw = expectedLang
		}
		code, label, prio := normalizeSubtitleLangInfo(langRaw)
		isAss := fmtLower == "ass" || fmtLower == "ssa" || strings.HasSuffix(strings.ToLower(filename), ".ass") || strings.HasSuffix(strings.ToLower(filename), ".ssa")
		qScore := 12
		if isAss {
			qScore = 52
		}
		if reRuFansubGroup.MatchString(filename) {
			qScore += 24
		}
		if exactEpRe != nil && exactEpRe.MatchString(filename) {
			qScore += 14
		}
		qScore += min(45, int(math.Round(math.Log10(float64(row.SubDownloadsCnt+1))*16)))

		fmtUpper := strings.ToUpper(fmtLower)
		if fmtUpper == "" {
			fmtUpper = "SRT"
		}
		src := "OpenSubtitles · " + fmtUpper
		if row.SubDownloadsCnt > 0 {
			src += fmt.Sprintf(" · ↓%d", row.SubDownloadsCnt)
		}
		out = append(out, osRestCandidate{
			fileKey:        expectedLang + ":" + strings.ToLower(filename),
			idSubtitleFile: row.IDSubtitleFile,
			ranked: rankedSubTrack{
				priority:     prio,
				qualityScore: qScore,
				exactIDMatch: !strictTitle && imdbID != "",
				track: catalog.SubtitleTrack{
					Lang:      code,
					LangLabel: label,
					URL:       dlURL,
					Filename:  filename,
					Source:    src,
					Downloads: row.SubDownloadsCnt,
					Format:    fmtUpper,
				},
			},
		})
	}
	return out
}

// subDLFile is one unwrapped subtitle file from a SubDL season pack.
type subDLFile struct {
	Name        string `json:"name"`
	ReleaseName string `json:"release_name"`
	Season      int    `json:"season"`
	Episode     int    `json:"episode"`
	Language    string `json:"language"`
	Format      string `json:"format"`
	URL         string `json:"url"`
}

type subDLSubtitle struct {
	Name        string      `json:"name"`
	ReleaseName string      `json:"release_name"`
	URL         string      `json:"url"`
	Season      int         `json:"season"`
	Episode     int         `json:"episode"`
	EpisodeFrom int         `json:"episode_from"`
	EpisodeEnd  int         `json:"episode_end"`
	FullSeason  bool        `json:"full_season"`
	Files       []subDLFile `json:"unpack_files"`
}

type subDLResponse struct {
	Status    bool            `json:"status"`
	Error     string          `json:"error"`
	Subtitles []subDLSubtitle `json:"subtitles"`
}

// SubDLAPIKey returns the optional key enabling the SubDL subtitle source.
// Without a key the source is skipped silently, so no credentials are required.
func SubDLAPIKey() string {
	return strings.TrimSpace(os.Getenv("SUBDL_API_KEY"))
}

// FetchSubDLSubtitles queries the documented SubDL v1 API. It is enabled when
// SUBDL_API_KEY is set; unpacked episode files are preferred over season zips.
func FetchSubDLSubtitles(ctx context.Context, client *http.Client, apiKey, imdbID, title string, season, episode int, isMovie bool) ([]rankedSubTrack, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, nil
	}
	params := url.Values{}
	params.Set("api_key", apiKey)
	params.Set("languages", "RU,EN")
	params.Set("unpack", "1")
	params.Set("client", "custom_integration")
	params.Set("subs_per_page", "20")
	if reValidIMDbID.MatchString(imdbID) {
		params.Set("imdb_id", imdbID)
	} else if clean := strings.Join(strings.Fields(reTitleCleanPunct.ReplaceAllString(title, " ")), " "); clean != "" {
		params.Set("film_name", clean)
	} else {
		return nil, nil
	}
	if isMovie {
		params.Set("type", "movie")
	} else {
		params.Set("type", "tv")
		if season > 0 {
			params.Set("season_number", fmt.Sprint(season))
		}
		if episode > 0 {
			params.Set("episode_number", fmt.Sprint(episode))
		}
	}
	var resp subDLResponse
	if err := doGetJSON(ctx, client, "https://api.subdl.com/api/v1/subtitles?"+params.Encode(), map[string]string{
		"User-Agent": "DubDeskStudio/2.0",
		"Accept":     "application/json",
	}, &resp); err != nil {
		return nil, err
	}
	if !resp.Status || len(resp.Subtitles) == 0 {
		if resp.Error != "" {
			return nil, fmt.Errorf("SubDL: %s", resp.Error)
		}
		return nil, nil
	}

	var out []rankedSubTrack
	for _, sub := range resp.Subtitles {
		type fileRef struct {
			name, release, lang, format, relURL string
			season, episode                     int
		}
		var files []fileRef
		for _, f := range sub.Files {
			files = append(files, fileRef{
				name: f.Name, release: f.ReleaseName, lang: f.Language, format: f.Format,
				relURL: f.URL, season: f.Season, episode: f.Episode,
			})
		}
		if len(files) == 0 && sub.URL != "" {
			files = append(files, fileRef{
				name: sub.Name, release: sub.ReleaseName, format: "zip", relURL: sub.URL,
				season: sub.Season, episode: sub.Episode,
			})
		}
		for _, f := range files {
			if f.relURL == "" {
				continue
			}
			if !isMovie && episode > 0 && f.episode > 0 && f.episode != episode {
				continue
			}
			if !isMovie && season > 0 && f.season > 0 && f.season != season {
				continue
			}
			langRaw := f.lang
			if langRaw == "" && f.name != "" {
				langRaw = detectSubtitleLangFromFilename(f.name)
			}
			code, label, prio := normalizeSubtitleLangInfo(langRaw)
			if code != "ru" && code != "en" {
				continue
			}
			format := strings.ToUpper(strings.TrimSpace(f.format))
			if format == "" {
				format = "SRT"
			}
			dl := catalog.SanitizeHTTPSURL(f.relURL)
			if dl == "" {
				dl = "https://dl.subdl.com" + f.relURL
			}
			filename := strings.TrimSpace(f.name)
			if filename == "" {
				filename = fmt.Sprintf("%s_S%02dE%02d_%s.%s", imdbID, season, episode, code, strings.ToLower(format))
			}
			if reSubBatchBlock.MatchString(filename) && !isMovie {
				continue
			}
			qScore := 64
			if format == "ASS" || format == "SSA" {
				qScore += 10
			}
			if f.episode == episode && episode > 0 {
				qScore += 10
			}
			if f.release != "" && reOfficialFansub.MatchString(f.release) {
				qScore += 8
			}
			out = append(out, rankedSubTrack{
				priority:     prio,
				qualityScore: qScore,
				exactIDMatch: reValidIMDbID.MatchString(imdbID),
				track: catalog.SubtitleTrack{
					ID:        fmt.Sprintf("subdl-%s-%d-%d", code, len(out), f.episode),
					Lang:      code,
					LangLabel: label,
					URL:       dl,
					Filename:  filename,
					Source:    "SubDL · " + format,
					Format:    format,
				},
			})
		}
	}
	return out, nil
}

// detectSubtitleLangFromFilename recognizes RU/EN language hints in a filename.
func detectSubtitleLangFromFilename(name string) string {
	lower := strings.ToLower(name)
	if reSubRuFilename.MatchString(lower) {
		return "ru"
	}
	if reSubEnFilename.MatchString(lower) {
		return "en"
	}
	return ""
}

// FetchAnimeToshoSubtitles queries feed.animetosho.org/json for standalone ASS/SRT attachments
// extracted from anime fansub & WEB-DL releases.
func FetchAnimeToshoSubtitles(ctx context.Context, client *http.Client, title, titleRu string, season, episode int, isMovie bool) []rankedSubTrack {
	queryTitle := strings.TrimSpace(title)
	if queryTitle == "" {
		queryTitle = strings.TrimSpace(titleRu)
	}
	if queryTitle == "" {
		return nil
	}
	qStr := queryTitle
	if !isMovie && episode > 0 {
		qStr = fmt.Sprintf("%s %02d", queryTitle, episode)
	}

	var entries []struct {
		Title       string `json:"title"`
		Attachments []struct {
			URL      string `json:"url"`
			Filename string `json:"filename"`
		} `json:"attachments"`
	}
	endpoint := "https://feed.animetosho.org/json?q=" + url.QueryEscape(qStr)
	if err := doGetJSON(ctx, client, endpoint, map[string]string{"User-Agent": "DubDeskStudio/2.0"}, &entries); err != nil {
		return nil
	}

	var out []rankedSubTrack
	seen := make(map[string]struct{})
	for _, entry := range entries {
		if len(entry.Attachments) == 0 {
			continue
		}
		if !SubtitleTrackMatchesTitle(entry.Title, []string{queryTitle, titleRu}) {
			continue
		}
		if !isMovie && episode > 0 && !SubtitleTrackMatchesSeasonEpisode(entry.Title, season, episode) {
			continue
		}
		for _, att := range entry.Attachments {
			if att.URL == "" || att.Filename == "" {
				continue
			}
			lowerName := strings.ToLower(att.Filename)
			if strings.HasSuffix(lowerName, ".xz") || strings.HasSuffix(lowerName, ".7z") {
				continue
			}
			ext := reSubtitleFileExt.FindStringSubmatch(att.Filename)
			if len(ext) < 2 {
				continue
			}
			if _, dup := seen[att.URL]; dup {
				continue
			}
			seen[att.URL] = struct{}{}

			lang := "en"
			switch {
			case reSubRuFilename.MatchString(att.Filename) || strings.Contains(lowerName, "rus"):
				lang = "ru"
			case reSubEnFilename.MatchString(att.Filename) || strings.Contains(lowerName, "eng"):
				lang = "en"
			case strings.Contains(lowerName, "jpn") || strings.Contains(lowerName, "ja.") || strings.Contains(lowerName, ".ja."):
				continue
			}

			format := strings.ToUpper(ext[1])
			if format == "SSA" {
				format = "ASS"
			}
			code, label, prio := normalizeSubtitleLangInfo(lang)
			qScore := 64
			if format == "ASS" {
				qScore += 18
			}
			if reOfficialFansub.MatchString(entry.Title) {
				qScore += 12
			}
			out = append(out, rankedSubTrack{
				priority:     prio,
				qualityScore: qScore,
				track: catalog.SubtitleTrack{
					ID:        fmt.Sprintf("tosho-sub-%d", len(out)),
					Lang:      code,
					LangLabel: label,
					URL:       att.URL,
					Filename:  fmt.Sprintf("%s · %s", entry.Title, att.Filename),
					Source:    "AnimeTosho · " + format,
					Format:    format,
				},
			})
			if len(out) >= 12 {
				return out
			}
		}
	}
	return out
}

func dedupeNonEmptyTitles(titles []string, limit int) []string {
	seen := make(map[string]struct{}, len(titles))
	out := make([]string, 0, min(len(titles), max(1, limit)))
	for _, raw := range titles {
		clean := strings.Join(strings.Fields(reTitleCleanPunct.ReplaceAllString(raw, " ")), " ")
		if len([]rune(clean)) < 2 {
			continue
		}
		key := strings.ToLower(clean)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, clean)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// FetchSubf2mSubtitles searches subf2m.co for RU/EN subtitle ZIP archives across anime, series, and movies.
func FetchSubf2mSubtitles(ctx context.Context, client *http.Client, baseURL string, titles []string, season, episode int, isMovie bool) ([]rankedSubTrack, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "https://subf2m.co"
	}
	rawQueries := make([]string, 0, len(titles)+1)
	for _, t := range titles {
		rawQueries = append(rawQueries, t)
		if before, _, ok := strings.Cut(t, ":"); ok && len(strings.Fields(t)) > 3 {
			rawQueries = append(rawQueries, strings.TrimSpace(before))
		}
	}
	queries := dedupeNonEmptyTitles(rawQueries, 2)
	if len(queries) == 0 {
		return nil, nil
	}

	sfCtx, cancel := context.WithTimeout(ctx, 4500*time.Millisecond)
	defer cancel()
	headers := map[string]string{"User-Agent": browserSubUserAgent, "Accept": "text/html,application/xhtml+xml,*/*"}

	bestSlug := ""
	bestScore := 0.0
	var lastErr error
	for _, q := range queries {
		body, err := doGetText(sfCtx, client, base+"/subtitles/searchbytitle?query="+url.QueryEscape(q), headers)
		if err != nil {
			lastErr = err
			continue
		}
		for _, m := range reSubf2mTitleLink.FindAllStringSubmatch(body, -1) {
			slug := m[1]
			if slug == "/subtitles/searchbytitle" {
				continue
			}
			candTitle := strings.Join(strings.Fields(html.UnescapeString(m[2])), " ")
			if len([]rune(candTitle)) < 2 {
				continue
			}
			if !isMovie && season > 0 && HasWrongSeasonMarker(candTitle, season) {
				continue
			}
			sim := 0.0
			for _, t := range titles {
				if strings.TrimSpace(t) != "" {
					sim = max(sim, catalog.ComputeTitleSimilarity(t, candTitle))
				}
			}
			if sim < 0.48 {
				continue
			}
			score := sim
			if !isMovie {
				sMatch := reSubf2mSeasonNum.FindStringSubmatch(candTitle)
				if season >= 2 {
					if len(sMatch) > 0 {
						sNumStr := sMatch[1]
						if sNumStr == "" {
							sNumStr = sMatch[2]
						}
						if sNum, serr := strconv.Atoi(sNumStr); serr == nil && sNum == season {
							score += 0.15
						}
					}
				} else if len(sMatch) == 0 && !reSubf2mMovieWord.MatchString(candTitle) {
					score += 0.15
				}
			}
			if score > bestScore {
				bestScore = score
				bestSlug = slug
			}
		}
		if bestSlug != "" {
			break
		}
	}
	if bestSlug == "" {
		return nil, lastErr
	}

	langs := []struct {
		path string
		code string
	}{
		{"russian", "ru"},
		{"english", "en"},
	}
	perLang := make([][]rankedSubTrack, len(langs))
	errs := make([]error, len(langs))
	var wg sync.WaitGroup
	for i, lang := range langs {
		wg.Add(1)
		go func(idx int, lp, code string) {
			defer wg.Done()
			pageHTML, err := doGetText(sfCtx, client, base+bestSlug+"/"+lp, headers)
			if err != nil {
				errs[idx] = err
				return
			}
			perLang[idx] = parseSubf2mLangPage(base, pageHTML, code, season, episode, isMovie)
		}(i, lang.path, lang.code)
	}
	wg.Wait()

	var out []rankedSubTrack
	for _, list := range perLang {
		out = append(out, list...)
	}
	if len(out) == 0 {
		for _, err := range errs {
			if err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func parseSubf2mLangPage(base, pageHTML, langCode string, season, episode int, isMovie bool) []rankedSubTrack {
	indices := reSubf2mItemStart.FindAllStringIndex(pageHTML, -1)
	if len(indices) == 0 {
		return nil
	}
	var singles []rankedSubTrack
	var packs []rankedSubTrack
	seen := make(map[string]struct{})
	code, label, prio := normalizeSubtitleLangInfo(langCode)

	for i, loc := range indices {
		end := len(pageHTML)
		if i+1 < len(indices) {
			end = indices[i+1][0]
		}
		blk := pageHTML[loc[0]:end]
		hm := reSubf2mItemHref.FindStringSubmatch(blk)
		if len(hm) < 2 {
			continue
		}
		href := hm[1]
		if !strings.Contains(strings.ToLower(href), "/"+map[string]string{"ru": "russian", "en": "english"}[langCode]+"/") {
			continue
		}
		dlURL := base + href + "/download"
		if _, dup := seen[dlURL]; dup {
			continue
		}
		seen[dlURL] = struct{}{}

		rel := ""
		if ulm := reSubf2mScrollUL.FindStringSubmatch(blk); len(ulm) > 1 {
			if lim := reSubf2mLI.FindStringSubmatch(ulm[1]); len(lim) > 1 {
				rel = strings.Join(strings.Fields(html.UnescapeString(reHTMLTagStrip.ReplaceAllString(lim[1], " "))), " ")
			}
		}
		if rel == "" {
			rel = href
		}

		isAss := reSubf2mAssHint.MatchString(rel)
		format := "SRT"
		if isAss {
			format = "ASS"
		}
		qScore := 46
		if isAss {
			qScore += 8
		}
		idPart := href
		if slash := strings.LastIndex(href, "/"); slash >= 0 {
			idPart = href[slash+1:]
		}
		tr := catalog.SubtitleTrack{
			ID:        fmt.Sprintf("subf2m-%s-%s", code, idPart),
			Lang:      code,
			LangLabel: label,
			URL:       dlURL,
			Filename:  rel,
			Source:    "Subf2m · ZIP",
			Format:    format,
		}

		if isMovie {
			if len(singles) < 5 {
				singles = append(singles, rankedSubTrack{priority: prio, qualityScore: qScore, track: tr})
			}
			continue
		}

		isPack := reSubBatchBlock.MatchString(rel) || reSubf2mPackHint.MatchString(rel)
		if !isPack && SubtitleTrackMatchesSeasonEpisode(rel, season, episode) {
			if hasExplicitZipEpisodeMatch(rel, season, episode) {
				qScore += 6
			}
			if len(singles) < 5 {
				singles = append(singles, rankedSubTrack{priority: prio, qualityScore: qScore, track: tr})
			}
		} else if isPack && len(packs) < 2 {
			tr.Filename = fmt.Sprintf("%s [S%02dE%02d]", rel, max(1, season), max(1, episode))
			packs = append(packs, rankedSubTrack{priority: prio, qualityScore: qScore - 4, track: tr})
		}
	}

	out := append([]rankedSubTrack{}, singles...)
	if len(out) < 2 && len(packs) > 0 {
		need := 2 - len(out)
		if need > len(packs) {
			need = len(packs)
		}
		out = append(out, packs[:need]...)
	}
	return out
}

// FetchYIFYSubtitles fetches RU/EN subtitle ZIPs for movies by IMDb ID from yifysubtitles.ch.
func FetchYIFYSubtitles(ctx context.Context, client *http.Client, baseURL, imdbID, _ string) ([]rankedSubTrack, error) {
	if !reValidIMDbID.MatchString(strings.TrimSpace(imdbID)) {
		return nil, nil
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "https://yifysubtitles.ch"
	}
	yfCtx, cancel := context.WithTimeout(ctx, 4000*time.Millisecond)
	defer cancel()
	body, err := doGetText(yfCtx, client, base+"/movie-imdb/"+url.PathEscape(strings.TrimSpace(imdbID)), map[string]string{
		"User-Agent": browserSubUserAgent,
		"Accept":     "text/html,application/xhtml+xml,*/*",
	})
	if err != nil {
		return nil, err
	}

	type yifyCand struct {
		rating int
		ranked rankedSubTrack
	}
	var ruList, enList []yifyCand
	for _, m := range reYifyRow.FindAllStringSubmatch(body, -1) {
		rowID := m[1]
		rowHTML := m[2]
		lm := reYifyLang.FindStringSubmatch(rowHTML)
		if len(lm) < 2 {
			continue
		}
		langName := strings.ToLower(strings.TrimSpace(lm[1]))
		langCode := ""
		switch langName {
		case "russian":
			langCode = "ru"
		case "english":
			langCode = "en"
		default:
			continue
		}
		hm := reYifyHref.FindStringSubmatch(rowHTML)
		if len(hm) < 3 {
			continue
		}
		slug := hm[2]
		rating := 0
		if rm := reYifyRating.FindStringSubmatch(rowHTML); len(rm) > 1 {
			rating, _ = strconv.Atoi(rm[1])
		}
		release := slug
		if relMatch := reYifyRelease.FindStringSubmatch(rowHTML); len(relMatch) > 1 {
			if cleaned := strings.Join(strings.Fields(html.UnescapeString(relMatch[1])), " "); cleaned != "" {
				release = cleaned
			}
		}
		code, label, prio := normalizeSubtitleLangInfo(langCode)
		qScore := 48 + max(0, min(15, rating))
		cand := yifyCand{
			rating: rating,
			ranked: rankedSubTrack{
				priority:     prio,
				qualityScore: qScore,
				exactIDMatch: true,
				track: catalog.SubtitleTrack{
					ID:        "yify-" + rowID,
					Lang:      code,
					LangLabel: label,
					URL:       base + "/subtitle/" + slug + ".zip",
					Filename:  release,
					Source:    "YIFYSubtitles · ZIP",
					Format:    "SRT",
				},
			},
		}
		if langCode == "ru" {
			ruList = append(ruList, cand)
		} else {
			enList = append(enList, cand)
		}
	}

	sort.SliceStable(ruList, func(i, j int) bool { return ruList[i].rating > ruList[j].rating })
	sort.SliceStable(enList, func(i, j int) bool { return enList[i].rating > enList[j].rating })
	var out []rankedSubTrack
	for i := 0; i < len(ruList) && i < 4; i++ {
		out = append(out, ruList[i].ranked)
	}
	for i := 0; i < len(enList) && i < 4; i++ {
		out = append(out, enList[i].ranked)
	}
	return out, nil
}
