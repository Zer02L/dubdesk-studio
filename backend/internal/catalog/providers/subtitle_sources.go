package providers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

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
)

// FetchAnime365Subtitles queries Anime365 mirrors for official & fansub ASS files by MAL ID.
func FetchAnime365Subtitles(ctx context.Context, client *http.Client, baseURL string, malID int64, episode int) ([]rankedSubTrack, error) {
	if malID <= 0 {
		return nil, nil
	}
	mirrors := []string{
		"https://smotret-anime.com",
		"https://smotret-anime.co",
		"https://smotret-anime.ru",
		"https://anime-365.ru",
	}
	if strings.TrimSpace(baseURL) != "" {
		mirrors = []string{strings.TrimRight(strings.TrimSpace(baseURL), "/")}
	}

	var lastErr error
	for _, mirror := range mirrors {
		tracks, err := fetchAnime365FromBase(ctx, client, mirror, malID, episode)
		if err != nil {
			lastErr = err
			continue
		}
		if len(tracks) > 0 {
			return tracks, nil
		}
	}
	return nil, lastErr
}

func fetchAnime365FromBase(ctx context.Context, client *http.Client, baseURL string, malID int64, episode int) ([]rankedSubTrack, error) {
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
	for _, series := range seriesResp.Data {
		for _, ep := range series.Episodes {
			if ep.EpisodeInt != episode {
				continue
			}
			p := epTypePriority(ep.EpisodeType)
			if p < bestPrio {
				bestPrio = p
				targetEpID = ep.ID
				baseName = series.Titles.En
				if baseName == "" {
					baseName = series.Titles.Romaji
				}
			}
		}
	}
	if targetEpID == 0 || bestPrio >= 9 {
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
		qScore := 72
		if reRuFansubGroup.MatchString(author) {
			qScore = 88
		}
		if reOfficialFansub.MatchString(author) {
			qScore = 92
		}
		if strings.Contains(strings.ToLower(author), "crunchyroll") {
			qScore = 105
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
				URL:       fmt.Sprintf("%s/episodeTranslations/%d.ass?willcache", dlHost, tr.ID),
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

type iaSearchResponse struct {
	Response struct {
		Docs []struct {
			Identifier string `json:"identifier"`
		} `json:"docs"`
	} `json:"response"`
}

type iaMetadataResponse struct {
	Files []struct {
		Name   string `json:"name"`
		Format string `json:"format"`
		Size   string `json:"size"`
	} `json:"files"`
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

// FetchInternetArchiveSubtitles searches archive.org for standalone subtitle
// files (keyless, HTTPS allowlisted) and scores them against title/episode.
func FetchInternetArchiveSubtitles(ctx context.Context, client *http.Client, title, titleRu string, season, episode int, isMovie bool) []rankedSubTrack {
	titles := make([]string, 0, 2)
	if clean := strings.Join(strings.Fields(reTitleCleanPunct.ReplaceAllString(title, " ")), " "); len([]rune(clean)) >= 3 {
		titles = append(titles, clean)
	}
	if cleanRu := strings.Join(strings.Fields(reTitleCleanPunct.ReplaceAllString(titleRu, " ")), " "); len([]rune(cleanRu)) >= 3 && (len(titles) == 0 || !strings.EqualFold(cleanRu, titles[0])) {
		titles = append(titles, cleanRu)
	}
	if len(titles) == 0 {
		return nil
	}

	seenIDs := make(map[string]struct{})
	var ids []string
	for _, name := range titles {
		queries := []string{name + " subtitles"}
		if !isMovie && episode > 0 {
			queries = append([]string{fmt.Sprintf("%s S%02dE%02d subtitles", name, season, episode)}, queries...)
		}
		for _, q := range queries {
			params := url.Values{}
			params.Set("q", q)
			params.Set("fl[]", "identifier")
			params.Set("rows", "6")
			params.Set("page", "1")
			params.Set("output", "json")
			var found iaSearchResponse
			if err := doGetJSON(ctx, client, "https://archive.org/advancedsearch.php?"+params.Encode(), map[string]string{
				"User-Agent": "DubDeskStudio/2.0",
			}, &found); err != nil {
				continue
			}
			for _, doc := range found.Response.Docs {
				id := strings.TrimSpace(doc.Identifier)
				if id == "" {
					continue
				}
				if _, dup := seenIDs[id]; dup {
					continue
				}
				seenIDs[id] = struct{}{}
				ids = append(ids, id)
				if len(ids) >= 8 {
					break
				}
			}
			if len(ids) >= 8 {
				break
			}
		}
	}

	var out []rankedSubTrack
	for _, id := range ids {
		var meta iaMetadataResponse
		if err := doGetJSON(ctx, client, "https://archive.org/metadata/"+url.PathEscape(id), map[string]string{
			"User-Agent": "DubDeskStudio/2.0",
		}, &meta); err != nil {
			continue
		}
		for _, file := range meta.Files {
			name := strings.TrimSpace(file.Name)
			ext := reSubtitleFileExt.FindStringSubmatch(strings.ToLower(name))
			if len(ext) < 2 || reSubBatchBlock.MatchString(name) {
				continue
			}
			code, label, prio := normalizeSubtitleLangInfo(detectSubtitleLangFromFilename(name))
			if code != "ru" && code != "en" {
				continue
			}
			epScore := 0
			if !isMovie && episode > 0 {
				epScore = ScoreEpisodeFilename(name, episode)
				if epScore == 0 && !strings.Contains(strings.ToLower(id), "s"+fmt.Sprintf("%02d", season)+"e"+fmt.Sprintf("%02d", episode)) {
					continue
				}
			}
			format := strings.ToUpper(ext[1])
			if format == "SSA" {
				format = "ASS"
			}
			qScore := 22
			if epScore >= 80 {
				qScore += 24
			}
			if format == "ASS" {
				qScore += 10
			}
			if catalog.ComputeTitleSimilarity(titles[0], name) >= 0.55 {
				qScore += 12
			}
			dl := "https://archive.org/download/" + url.PathEscape(id) + "/" + (&url.URL{Path: name}).EscapedPath()
			out = append(out, rankedSubTrack{
				priority:     prio,
				qualityScore: qScore,
				track: catalog.SubtitleTrack{
					ID:        fmt.Sprintf("ia-sub-%s-%d", id, len(out)),
					Lang:      code,
					LangLabel: label,
					URL:       dl,
					Filename:  name,
					Source:    "Archive.org · " + format,
					Format:    format,
				},
			})
		}
	}
	return out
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
