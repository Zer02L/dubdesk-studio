package providers

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
)

var allowedSubtitleHosts = []string{
	"opensubtitles-v3.strem.io",
	"subs5.strem.io",
	"dl.opensubtitles.org",
	"opensubtitles.org",
	"dl.opensubtitles.com",
	"api.opensubtitles.com",
	"smotret-anime.co",
	"smotret-anime.com",
	"www.subtitlecat.com",
	"subtitlecat.com",
	"raw.githubusercontent.com",
	"archive.org",
	"anisub.watchflix.tech",
	"watchflix.tech",
	"anisub.tv",
	"anilibria.top",
}

var (
	reSeasonDetectA   = regexp.MustCompile(`(?i)\bseason\s*(\d+)\b`)
	reSeasonDetectB   = regexp.MustCompile(`(?i)\b(\d+)(?:nd|rd|th)\s+season\b`)
	reSeasonDetectC   = regexp.MustCompile(`(?i)\b(\d+)\s*сезон\b`)
	reValidIMDbID     = regexp.MustCompile(`^tt\d{5,12}$`)
	reOfficialFansub  = regexp.MustCompile(`(?i)crunchyroll|subsplease|erai|wakanim|netflix|hidive`)
	reRuFansubGroup   = regexp.MustCompile(`(?i)anilibria|crunchyroll|subsplease|erai|horrible|animedia|studioband|wakanim|netflix|kazoku|anirise|medusa|sovetromantica`)
	reSubBatchBlock   = regexp.MustCompile(`(?i)\b(?:batch|complete|pack|trailer|pv|promo|preview)\b`)
	reSubCatLink      = regexp.MustCompile(`href="(subs/[^"]+\.html)"[^>]*>([^<]+)<`)
	reSubCatSrtLink   = regexp.MustCompile(`href="(/subs/[^"]+\.srt)"`)
	reSubCatLangSuf   = regexp.MustCompile(`(?i)[-_][a-z]{2}(?:-[a-z]{2})?\.srt$`)
	reArrowTimingLine = regexp.MustCompile(`\d{1,2}:\d{2}[.,]\d{1,3}\s*-->\s*`)
	reAssDialogueLine = regexp.MustCompile(`(?im)^dialogue\s*:`)
	reAssNamedSpeaker = regexp.MustCompile(`(?im)^dialogue\s*:[^,\n]*,[^,\n]*,[^,\n]*,[^,\n]*,([A-Za-zА-Яа-яЁё][A-Za-zА-Яа-яЁё0-9 _.-]{1,24}),`)
	reMicroDVDBracket = regexp.MustCompile(`\{\d+\}\{\d+\}`)
)

// IsAllowedSubtitleHost validates HTTPS hosts allowed for online subtitle downloading.
func IsAllowedSubtitleHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return false
	}
	for _, allowed := range allowedSubtitleHosts {
		if h == allowed || strings.HasSuffix(h, "."+allowed) {
			return true
		}
	}
	return false
}

// ValidateSubtitleURL verifies HTTPS scheme and allowlisted subtitle domain.
func ValidateSubtitleURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || !strings.EqualFold(u.Scheme, "https") || !IsAllowedSubtitleHost(u.Hostname()) {
		return nil, errors.New("subtitle URL host not in HTTPS allowlist")
	}
	return u, nil
}

// DownloadOnlineSubtitle downloads an allowlisted HTTPS subtitle file, unzips gzip payloads,
// detects/normalizes charset via subtitles.DecodeBytes, and validates subtitle syntax.
func DownloadOnlineSubtitle(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	u, err := ValidateSubtitleURL(rawURL)
	if err != nil {
		return nil, err
	}
	if client == nil {
		client = http.DefaultClient
	}
	ua := "DubDeskStudio/2.0"
	if strings.Contains(strings.ToLower(u.Hostname()), "opensubtitles.org") {
		ua = "TemporaryUserAgent"
	}

	reqClient := *client
	reqClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many subtitle redirects")
		}
		_, verr := ValidateSubtitleURL(req.URL.String())
		return verr
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "text/plain, application/x-subrip, text/vtt, application/gzip, */*")

	resp, err := reqClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("upstream subtitle HTTP %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 5<<20))
	if err != nil {
		return nil, err
	}
	if len(raw) < 10 {
		return nil, errors.New("subtitle response too small")
	}

	// Gzip decompression if upstream returns raw compressed bytes (magic 1F 8B)
	if len(raw) > 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		gz, gerr := gzip.NewReader(bytes.NewReader(raw))
		if gerr != nil {
			return nil, fmt.Errorf("gzip open: %w", gerr)
		}
		unzipped, rerr := io.ReadAll(io.LimitReader(gz, 5<<20))
		_ = gz.Close()
		if rerr != nil {
			return nil, fmt.Errorf("gzip read: %w", rerr)
		}
		raw = unzipped
	}

	decoded, _, derr := subtitles.DecodeBytes(raw, "auto")
	if derr != nil {
		decoded = string(raw)
	}
	if !LooksLikeValidSubtitleText(decoded) {
		return nil, errors.New("downloaded payload does not look like valid ASS/SRT/VTT subtitles")
	}
	return []byte(decoded), nil
}

// LooksLikeValidSubtitleText rejects HTML error pages and verifies subtitle timing markers.
func LooksLikeValidSubtitleText(text string) bool {
	if len(text) < 20 {
		return false
	}
	headLen := min(400, len(text))
	head := strings.ToLower(text[:headLen])
	if strings.Contains(head, "<!doctype html") || strings.Contains(head, "<html") || strings.Contains(head, "<head>") {
		return false
	}
	return reArrowTimingLine.MatchString(text) || reAssDialogueLine.MatchString(text) || reMicroDVDBracket.MatchString(text)
}

func scoreDownloadedSubtitleQuality(text, expectedLang string) float64 {
	arrows := len(reArrowTimingLine.FindAllStringIndex(text, -1))
	assLines := len(reAssDialogueLine.FindAllStringIndex(text, -1))
	cueCount := max(arrows, assLines)
	if cueCount < 3 {
		return -1
	}
	if expectedLang == "ru" {
		cyrCount, latCount := 0, 0
		for _, r := range text {
			switch {
			case (r >= 'А' && r <= 'я') || r == 'Ё' || r == 'ё':
				cyrCount++
			case unicode.Is(unicode.Latin, r):
				latCount++
			}
		}
		if cyrCount < 40 || float64(cyrCount) < float64(latCount)*0.25 {
			return -1
		}
	}

	score := min(80.0, float64(cueCount)*0.4)
	if cueCount >= 35 {
		score += 25
	}
	if assLines >= 20 {
		score += 18
	}
	if reAssNamedSpeaker.MatchString(text) {
		score += 16
	}
	return score
}

func normalizeSubtitleLangInfo(raw string) (code, label string, priority int) {
	lower := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case lower == "ru" || lower == "rus" || strings.HasPrefix(lower, "ru-") || strings.Contains(lower, "russian"):
		return "ru", "Русский (RU)", 0
	case lower == "en" || lower == "eng" || strings.HasPrefix(lower, "en-") || strings.Contains(lower, "english"):
		return "en", "English (EN)", 1
	case lower == "uk" || lower == "ukr":
		return "uk", "Українська (UK)", 2
	case lower == "ja" || lower == "jpn":
		return "ja", "日本語 (JA)", 3
	default:
		if lower == "" {
			lower = "other"
		}
		return lower, strings.ToUpper(lower), 9
	}
}

type rankedSubTrack struct {
	track        catalog.SubtitleTrack
	priority     int
	qualityScore int
}

// FetchAnime365Subtitles queries smotret-anime.com / .co for official & fansub ASS files by MAL ID.
func FetchAnime365Subtitles(ctx context.Context, client *http.Client, baseURL string, malID int64, episode int) ([]rankedSubTrack, error) {
	if malID <= 0 {
		return nil, nil
	}
	if baseURL == "" {
		baseURL = "https://smotret-anime.com"
	}
	baseURL = strings.TrimRight(baseURL, "/")

	var seriesResp struct {
		Data []struct {
			ID     int64 `json:"id"`
			Titles struct {
				Ru     string `json:"ru"`
				Romaji string `json:"romaji"`
				En     string `json:"en"`
			} `json:"titles"`
			Episodes []struct {
				ID          int64  `json:"id"`
				EpisodeInt  int    `json:"episodeInt"`
				EpisodeType string `json:"episodeType"`
			} `json:"episodes"`
		} `json:"data"`
	}
	if err := doGetJSON(ctx, client, fmt.Sprintf("%s/api/series?myAnimeListId=%d", baseURL, malID), map[string]string{"User-Agent": "DubDeskStudio/2.0"}, &seriesResp); err != nil {
		return nil, err
	}
	if len(seriesResp.Data) == 0 {
		return nil, nil
	}
	series := seriesResp.Data[0]
	var targetEpID int64
	for _, ep := range series.Episodes {
		if ep.EpisodeInt == episode && (ep.EpisodeType == "tv" || ep.EpisodeType == "ona" || ep.EpisodeType == "ova" || ep.EpisodeType == "movie") {
			targetEpID = ep.ID
			break
		}
	}
	if targetEpID == 0 {
		for _, ep := range series.Episodes {
			if ep.EpisodeInt == episode {
				targetEpID = ep.ID
				break
			}
		}
	}
	if targetEpID == 0 {
		return nil, nil
	}

	var epResp struct {
		Data struct {
			Translations []struct {
				ID             int64  `json:"id"`
				Type           string `json:"type"`
				TypeKind       string `json:"typeKind"`
				TypeLang       string `json:"typeLang"`
				IsActive       *int   `json:"isActive"`
				Height         int    `json:"height"`
				AuthorsSummary string `json:"authorsSummary"`
			} `json:"translations"`
		} `json:"data"`
	}
	if err := doGetJSON(ctx, client, fmt.Sprintf("%s/api/episodes/%d", baseURL, targetEpID), map[string]string{"User-Agent": "DubDeskStudio/2.0"}, &epResp); err != nil {
		return nil, err
	}

	baseName := series.Titles.En
	if baseName == "" {
		baseName = series.Titles.Romaji
	}
	if baseName == "" {
		baseName = fmt.Sprintf("MAL%d", malID)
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
		qScore := 72
		if reOfficialFansub.MatchString(author) {
			qScore = 90
		}
		if tr.Height >= 1080 {
			qScore += 8
		}
		code, label, prio := normalizeSubtitleLangInfo(lang)
		out = append(out, rankedSubTrack{
			priority:     prio,
			qualityScore: qScore,
			track: catalog.SubtitleTrack{
				ID:        fmt.Sprintf("a365-%d", tr.ID),
				Lang:      code,
				LangLabel: label,
				URL:       fmt.Sprintf("https://smotret-anime.co/episodeTranslations/%d.ass?willcache", tr.ID),
				Filename:  fmt.Sprintf("%s - E%s [%s] (%s).ass", baseName, paddedEp, author, strings.ToUpper(lang)),
				Source:    fmt.Sprintf("Anime365 · ASS · %s", author),
				Format:    "ASS",
			},
		})
	}
	return out, nil
}

// FetchSubtitleCatFallback searches subtitlecat.com for fallback RU/EN SRT subtitles.
func FetchSubtitleCatFallback(ctx context.Context, client *http.Client, title string, season, episode int) []rankedSubTrack {
	clean := strings.Join(strings.Fields(reTitleCleanPunct.ReplaceAllString(title, " ")), " ")
	if len([]rune(clean)) < 3 {
		return nil
	}
	sPad := fmt.Sprintf("%02d", season)
	ePad := fmt.Sprintf("%02d", episode)
	queries := []string{fmt.Sprintf("%s S%sE%s", clean, sPad, ePad), fmt.Sprintf("%s %s", clean, ePad)}

	seExactRe := regexp.MustCompile(fmt.Sprintf(`(?i)\bs0?%de0?%d(?:$|[^\d])`, season, episode))
	epTokenRe := regexp.MustCompile(fmt.Sprintf(`(?i)(?:^|[\s._\-\[])(?:e|ep\.?\s*)?0?%d(?:[\s._\-\]]|$)`, episode))

	seenHref := make(map[string]struct{})
	type pageMatch struct {
		href string
		text string
	}
	var matches []pageMatch

	for _, q := range queries {
		body, err := doGetText(ctx, client, "https://www.subtitlecat.com/index.php?search="+url.QueryEscape(q), map[string]string{"User-Agent": "Mozilla/5.0"})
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

	var results []rankedSubTrack
	for _, match := range matches {
		pageHTML, err := doGetText(ctx, client, "https://www.subtitlecat.com/"+match.href, map[string]string{"User-Agent": "Mozilla/5.0"})
		if err != nil || pageHTML == "" {
			continue
		}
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
			results = append(results, rankedSubTrack{
				priority:     prio,
				qualityScore: qScore,
				track: catalog.SubtitleTrack{
					ID:        fmt.Sprintf("subcat-%s-%d", lang, len(results)),
					Lang:      code,
					LangLabel: label,
					URL:       "https://www.subtitlecat.com" + rel,
					Filename:  fmt.Sprintf("%s (%s).srt", match.text, strings.ToUpper(lang)),
					Source:    "SubtitleCat · SRT",
					Format:    "SRT",
				},
			})
		}
	}
	return results
}

func detectSeasonFromSubtitleTitle(title string, fallback int) int {
	if fallback > 1 {
		return fallback
	}
	for _, re := range []*regexp.Regexp{reSeasonDetectA, reSeasonDetectB, reSeasonDetectC} {
		if m := re.FindStringSubmatch(title); len(m) > 1 {
			if n, err := strconv.Atoi(m[1]); err == nil && n >= 2 && n <= 20 {
				return n
			}
		}
	}
	return max(1, fallback)
}

// SubtitleDiscoveryService aggregates Anime365, AniSub.tv VTT, OpenSubtitles REST/v3, and SubtitleCat.
type SubtitleDiscoveryService struct {
	Client *http.Client
}

func NewSubtitleDiscoveryService(client *http.Client) *SubtitleDiscoveryService {
	return &SubtitleDiscoveryService{Client: client}
}

func (s *SubtitleDiscoveryService) SearchExtraSubtitles(ctx context.Context, q catalog.SubtitleQuery) ([]catalog.SubtitleTrack, []catalog.ProviderStatus) {
	title := strings.TrimSpace(q.TitleEn)
	if title == "" {
		title = strings.TrimSpace(q.Title)
	}
	titleRu := strings.TrimSpace(q.TitleRu)
	cleanTitle := strings.Join(strings.Fields(reTitleCleanPunct.ReplaceAllString(title, " ")), " ")
	season := detectSeasonFromSubtitleTitle(title+" "+titleRu, q.Season)
	episode := max(1, q.Episode)
	hasValidIMDb := reValidIMDbID.MatchString(q.IMDbID)

	if !hasValidIMDb && cleanTitle == "" && titleRu == "" && q.MALID <= 0 {
		return nil, nil
	}

	var mu sync.Mutex
	var collected []rankedSubTrack
	seenURLs := make(map[string]struct{})
	seenFileKeys := make(map[string]struct{})
	var statuses []catalog.ProviderStatus

	pushTrack := func(rt rankedSubTrack) {
		if rt.track.URL == "" {
			return
		}
		if _, dup := seenURLs[rt.track.URL]; dup {
			return
		}
		seenURLs[rt.track.URL] = struct{}{}
		collected = append(collected, rt)
	}

	var wg sync.WaitGroup

	// 1. Anime365 (ASS by MAL ID)
	if q.MALID > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started := time.Now()
			tracks, err := FetchAnime365Subtitles(ctx, s.Client, "", q.MALID, episode)
			mu.Lock()
			for _, t := range tracks {
				pushTrack(t)
			}
			statuses = append(statuses, catalog.ProviderStatus{
				Provider:  "anime365",
				OK:        err == nil,
				LatencyMs: time.Since(started).Milliseconds(),
				Count:     len(tracks),
				Error:     errString(err),
			})
			mu.Unlock()
		}()
	}

	// 2. AniSub.tv VTT synced subtitles
	if cleanTitle != "" || titleRu != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started := time.Now()
			searchTitle := cleanTitle
			if searchTitle == "" {
				searchTitle = titleRu
			}
			res := SearchAnisubTvEpisode(ctx, s.Client, searchTitle, "", titleRu, "", season, episode, q.MALID > 0 || q.AniLibriaID > 0 || titleRu != "", false)
			count := 0
			if res != nil && len(res.Subtitles) > 0 {
				epPad := fmt.Sprintf("%02d", episode)
				mu.Lock()
				for _, sub := range res.Subtitles {
					code, label, prio := normalizeSubtitleLangInfo(sub.Lang)
					qScore := 40
					if sub.Lang == "ru" {
						qScore = 96
					} else if sub.Lang == "en" {
						qScore = 86
					}
					pushTrack(rankedSubTrack{
						priority:     prio,
						qualityScore: qScore,
						track: catalog.SubtitleTrack{
							ID:        fmt.Sprintf("anisubtv-sub-%s-e%d-%s", res.Slug, episode, sub.Lang),
							Lang:      code,
							LangLabel: label,
							URL:       sub.URL,
							Filename:  fmt.Sprintf("%s - E%s [AniSub.tv Sync] (%s).vtt", res.Title, epPad, strings.ToUpper(sub.Lang)),
							Source:    "AniSub.tv · VTT (Синхронно с видео)",
							Format:    "VTT",
						},
					})
					count++
				}
				mu.Unlock()
			}
			mu.Lock()
			statuses = append(statuses, catalog.ProviderStatus{
				Provider:  "anisubtv_subtitles",
				OK:        true,
				LatencyMs: time.Since(started).Milliseconds(),
				Count:     count,
			})
			mu.Unlock()
		}()
	}

	// 3. OpenSubtitles REST alphabetical query + Stremio v3
	if hasValidIMDb {
		imdbNum := strings.TrimLeft(strings.TrimPrefix(strings.ToLower(q.IMDbID), "tt"), "0")
		if imdbNum == "" {
			imdbNum = strings.TrimPrefix(strings.ToLower(q.IMDbID), "tt")
		}
		exactEpRe := regexp.MustCompile(fmt.Sprintf(`(?i)(?:s0?%d[._\-\s]*e0?%d(?:$|[^\d])|(?:^|[^a-z0-9])e0?%d(?:$|[^\d])|\b0?%d\b)`, season, episode, episode, episode))

		queryOSRest := func(pathSuffix, expectedLang string, strictTitle bool) {
			var rows []osRestRow
			if err := doGetJSON(ctx, s.Client, "https://rest.opensubtitles.org/search/"+pathSuffix, map[string]string{
				"User-Agent": "TemporaryUserAgent",
				"Accept":     "application/json",
			}, &rows); err != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, row := range rows {
				dlURL := catalog.SanitizeHTTPSURL(row.SubDownloadLink)
				if dlURL == "" {
					continue
				}
				if row.SeriesEpisode > 0 && row.SeriesEpisode != episode {
					continue
				}
				if row.SeriesSeason > 0 && row.SeriesSeason != season {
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
					filename = fmt.Sprintf("%s_S%02dE%02d_%s.%s", q.IMDbID, season, episode, expectedLang, ext)
				}
				if reSubBatchBlock.MatchString(filename) {
					continue
				}
				fileKey := expectedLang + ":" + strings.ToLower(filename)
				if _, dup := seenFileKeys[fileKey]; dup {
					continue
				}
				seenFileKeys[fileKey] = struct{}{}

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
					qScore = 32
				}
				if reRuFansubGroup.MatchString(filename) {
					qScore += 24
				}
				if exactEpRe.MatchString(filename) {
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
				pushTrack(rankedSubTrack{
					priority:     prio,
					qualityScore: qScore,
					track: catalog.SubtitleTrack{
						ID:        fmt.Sprintf("osrest-%s-%d", row.IDSubtitleFile, len(collected)),
						Lang:      code,
						LangLabel: label,
						URL:       dlURL,
						Filename:  filename,
						Source:    src,
						Downloads: row.SubDownloadsCnt,
						Format:    fmtUpper,
					},
				})
			}
		}

		wg.Add(2)
		go func() {
			defer wg.Done()
			queryOSRest(fmt.Sprintf("episode-%d/imdbid-%s/season-%d/sublanguageid-rus", episode, imdbNum, season), "ru", false)
		}()
		go func() {
			defer wg.Done()
			queryOSRest(fmt.Sprintf("episode-%d/imdbid-%s/season-%d/sublanguageid-eng", episode, imdbNum, season), "en", false)
		}()
	}

	wg.Wait()

	// Fallback: SubtitleCat if <2 RU or EN tracks found
	mu.Lock()
	ruCnt, enCnt := 0, 0
	for _, rt := range collected {
		if rt.track.Lang == "ru" {
			ruCnt++
		} else if rt.track.Lang == "en" {
			enCnt++
		}
	}
	mu.Unlock()

	if (ruCnt < 2 || enCnt < 2) && cleanTitle != "" {
		shortTitle := cleanTitle
		if before, _, ok := strings.Cut(cleanTitle, ":"); ok {
			shortTitle = strings.TrimSpace(before)
		}
		for _, t := range FetchSubtitleCatFallback(ctx, s.Client, shortTitle, season, episode) {
			mu.Lock()
			pushTrack(t)
			mu.Unlock()
		}
	}

	sort.SliceStable(collected, func(i, j int) bool {
		if collected[i].priority != collected[j].priority {
			return collected[i].priority < collected[j].priority
		}
		return collected[i].qualityScore > collected[j].qualityScore
	})

	var ruTracks, enTracks, otherTracks []catalog.SubtitleTrack
	for _, rt := range collected {
		switch rt.track.Lang {
		case "ru":
			if len(ruTracks) < 15 {
				ruTracks = append(ruTracks, rt.track)
			}
		case "en":
			if len(enTracks) < 10 {
				enTracks = append(enTracks, rt.track)
			}
		default:
			if len(otherTracks) < 4 {
				otherTracks = append(otherTracks, rt.track)
			}
		}
	}
	out := make([]catalog.SubtitleTrack, 0, len(ruTracks)+len(enTracks)+len(otherTracks))
	out = append(out, ruTracks...)
	out = append(out, enTracks...)
	out = append(out, otherTracks...)
	return out, statuses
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

func (s *SubtitleDiscoveryService) FetchBestSubtitles(ctx context.Context, q catalog.SubtitleQuery) (*catalog.BestSubtitlesResult, error) {
	tracks, _ := s.SearchExtraSubtitles(ctx, q)
	if len(tracks) == 0 {
		return nil, errors.New("no online subtitle tracks found")
	}

	var ruCands, enCands, otherCands []catalog.SubtitleTrack
	for _, tr := range tracks {
		switch tr.Lang {
		case "ru":
			if len(ruCands) < 8 {
				ruCands = append(ruCands, tr)
			}
		case "en":
			if len(enCands) < 6 {
				enCands = append(enCands, tr)
			}
		default:
			if len(otherCands) < 3 {
				otherCands = append(otherCands, tr)
			}
		}
	}

	tryBest := func(list []catalog.SubtitleTrack, expectedLang string) (*catalog.SubtitleTrack, []byte) {
		var bestTrack *catalog.SubtitleTrack
		var bestRaw []byte
		bestScore := -1.0
		for _, tr := range list {
			raw, err := DownloadOnlineSubtitle(ctx, s.Client, tr.URL)
			if err != nil {
				continue
			}
			sc := scoreDownloadedSubtitleQuality(string(raw), expectedLang)
			if sc < 0 {
				continue
			}
			trCopy := tr
			if sc >= 55 {
				return &trCopy, raw
			}
			if sc > bestScore {
				bestScore = sc
				bestTrack = &trCopy
				bestRaw = raw
			}
		}
		return bestTrack, bestRaw
	}

	var ruTrack, enTrack *catalog.SubtitleTrack
	var ruRaw, enRaw []byte
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		ruTrack, ruRaw = tryBest(ruCands, "ru")
	}()
	go func() {
		defer wg.Done()
		enTrack, enRaw = tryBest(enCands, "en")
	}()
	wg.Wait()

	res := &catalog.BestSubtitlesResult{Candidates: tracks}
	if ruTrack != nil {
		res.Primary = ruTrack
		res.PrimaryRaw = ruRaw
		res.PrimaryLang = "ru"
		if enTrack != nil {
			res.Secondary = enTrack
			res.SecondaryRaw = enRaw
			res.SecondaryLang = "en"
		}
		return res, nil
	}
	if enTrack != nil {
		res.Primary = enTrack
		res.PrimaryRaw = enRaw
		res.PrimaryLang = "en"
		return res, nil
	}
	if otherTrack, otherRaw := tryBest(otherCands, "other"); otherTrack != nil {
		res.Primary = otherTrack
		res.PrimaryRaw = otherRaw
		res.PrimaryLang = otherTrack.Lang
		return res, nil
	}
	return nil, errors.New("failed to download a valid subtitle track")
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
