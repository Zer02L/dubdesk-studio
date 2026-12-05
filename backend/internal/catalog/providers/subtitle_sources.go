package providers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

var (
	reOfficialFansub = regexp.MustCompile(`(?i)crunchyroll|subsplease|erai|wakanim|netflix|hidive`)
	reRuFansubGroup  = regexp.MustCompile(`(?i)anilibria|crunchyroll|subsplease|erai|horrible|animedia|studioband|wakanim|netflix|kazoku|anirise|medusa|sovetromantica`)
	reSubBatchBlock  = regexp.MustCompile(`(?i)\b(?:batch|complete|pack|trailer|pv|promo|preview)\b`)
	reSubCatLink     = regexp.MustCompile(`href="(subs/[^"]+\.html)"[^>]*>([^<]+)<`)
	reSubCatSrtLink  = regexp.MustCompile(`href="(/subs/[^"]+\.srt)"`)
	reSubCatLangSuf  = regexp.MustCompile(`(?i)[-_][a-z]{2}(?:-[a-z]{2})?\.srt$`)
)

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
func FetchSubtitleCatFallback(ctx context.Context, client *http.Client, title string, season, episode int, isMovie bool) []rankedSubTrack {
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
			qScore = 32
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
