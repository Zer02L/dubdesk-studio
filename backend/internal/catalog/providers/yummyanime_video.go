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

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

type YummyKodikEpisodeResult struct {
	ID           string
	URL          string
	Quality      string
	DubLabel     string
	SubtitleMode string // "none" | "ru" | "en"
	TierRank     int
}

type YummyAnimeTVCard struct {
	ID    string
	Path  string
	Title string
	Year  int
}

type KodikTranslationOption struct {
	TranslationID   string
	TranslationType string
	MediaID         string
	MediaHash       string
	MediaType       string
	Label           string
}

var (
	reYummyCard         = regexp.MustCompile(`(?is)<a[^>]*href="(/\d+-[^"]+\.html)"[^>]*class="[^"]*fast-search-result-item[^"]*"[^>]*>(.*?)</a>`)
	reYummyFullCard     = regexp.MustCompile(`(?is)<a[^>]*class="[^"]*movie-item__link[^"]*"[^>]*href="(/\d+-[^"]+\.html)"[^>]*>(.*?)</a>`)
	reYummyMovieTitle   = regexp.MustCompile(`(?is)<div[^>]*class="[^"]*movie-item__title[^"]*"[^>]*>(.*?)</div>`)
	reYummyCardID       = regexp.MustCompile(`^/(\d+)-`)
	reYummyBoldTitle    = regexp.MustCompile(`(?is)<b>(.*?)</b>`)
	reYummySlugTrim     = regexp.MustCompile(`^/\d+-|\.html$`)
	reYummyOptionTag    = regexp.MustCompile(`(?is)<option\b([^>]*)>([^<]*)</option>`)
	reYummyAttrMediaID  = regexp.MustCompile(`(?i)\bdata-media-id="(\d+)"`)
	reYummyAttrMediaHsh = regexp.MustCompile(`(?i)\bdata-media-hash="([a-z0-9]+)"`)
	reYummyAttrDataID   = regexp.MustCompile(`(?i)\bdata-id="(\d+)"`)
	reYummyAttrValue    = regexp.MustCompile(`(?i)\bvalue="(\d+)"`)
	reYummyAttrTrType   = regexp.MustCompile(`(?i)\bdata-translation-type="([^"]+)"`)
	reYummyAttrMedType  = regexp.MustCompile(`(?i)\bdata-media-type="([^"]+)"`)
	reYummyEpCountTag   = regexp.MustCompile(`(?i)\(\d+\s*эп\.?\)`)
)

// ParseKodikTranslationOptions extracts allowed original/subtitled translation options from a Kodik embed HTML.
func ParseKodikTranslationOptions(kodikHTML string) []KodikTranslationOption {
	var out []KodikTranslationOption
	seen := make(map[string]struct{})
	for _, m := range reYummyOptionTag.FindAllStringSubmatch(kodikHTML, -1) {
		attrs, rawText := m[1], m[2]
		mid := reYummyAttrMediaID.FindStringSubmatch(attrs)
		mh := reYummyAttrMediaHsh.FindStringSubmatch(attrs)
		if len(mid) < 2 || len(mh) < 2 {
			continue
		}
		trID := ""
		if tm := reYummyAttrDataID.FindStringSubmatch(attrs); len(tm) > 1 {
			trID = tm[1]
		} else if vm := reYummyAttrValue.FindStringSubmatch(attrs); len(vm) > 1 {
			trID = vm[1]
		}
		trType := ""
		if ttm := reYummyAttrTrType.FindStringSubmatch(attrs); len(ttm) > 1 {
			trType = strings.TrimSpace(ttm[1])
		}
		medType := ""
		if mtm := reYummyAttrMedType.FindStringSubmatch(attrs); len(mtm) > 1 {
			medType = strings.TrimSpace(mtm[1])
		}
		label := strings.TrimSpace(reYummyEpCountTag.ReplaceAllString(decodeBasicHTML(rawText), ""))
		if label == "" {
			continue
		}
		isSubType := strings.EqualFold(trType, "subtitles")
		if strings.EqualFold(trType, "voice") && !IsCleanOriginalKodikLabel(label) {
			continue
		}
		if !isSubType && !IsAllowedKodikTranslation(label) {
			continue
		}
		key := mid[1] + ":" + mh[1] + ":" + trID
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, KodikTranslationOption{
			TranslationID:   trID,
			TranslationType: trType,
			MediaID:         mid[1],
			MediaHash:       mh[1],
			MediaType:       medType,
			Label:           label,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return RankKodikTranslation(out[i].Label) < RankKodikTranslation(out[j].Label)
	})
	return out
}

// ParseYummyAnimeTVSearchHTML parses fast-search and full-search HTML fragments from yummyanime.tv.
func ParseYummyAnimeTVSearchHTML(rawHTML string) []YummyAnimeTVCard {
	var results []YummyAnimeTVCard
	seen := make(map[string]struct{})
	addCard := func(relPath, body string, fromFull bool) {
		idMatch := reYummyCardID.FindStringSubmatch(relPath)
		if len(idMatch) < 2 {
			return
		}
		id := idMatch[1]
		if _, ok := seen[id]; ok {
			return
		}
		titleRaw := ""
		if !fromFull {
			if bm := reYummyBoldTitle.FindStringSubmatch(body); len(bm) > 1 {
				titleRaw = decodeBasicHTML(reHTMLTags.ReplaceAllString(bm[1], ""))
			}
		} else {
			if tm := reYummyMovieTitle.FindStringSubmatch(body); len(tm) > 1 {
				titleRaw = decodeBasicHTML(reHTMLTags.ReplaceAllString(tm[1], ""))
			} else if am := reAnisubImgAlt.FindStringSubmatch(body); len(am) > 1 {
				alt := decodeBasicHTML(am[1])
				titleRaw = strings.TrimSpace(strings.TrimPrefix(alt, "Постер к аниме "))
			}
		}
		if titleRaw == "" {
			return
		}
		seen[id] = struct{}{}
		year := 0
		if ym := reYearTag.FindString(body); ym != "" {
			year, _ = strconv.Atoi(ym)
		}
		results = append(results, YummyAnimeTVCard{
			ID:    id,
			Path:  relPath,
			Title: titleRaw,
			Year:  year,
		})
	}
	for _, m := range reYummyCard.FindAllStringSubmatch(rawHTML, -1) {
		addCard(m[1], m[2], false)
	}
	if len(results) == 0 {
		for _, m := range reYummyFullCard.FindAllStringSubmatch(rawHTML, -1) {
			addCard(m[1], m[2], true)
		}
	}
	return results
}

func appendQueriesWithShortPrefix(base []string) []string {
	seen := make(map[string]struct{}, len(base)*2)
	var out []string
	add := func(s string) {
		cleaned := strings.Join(strings.Fields(rePunctClean.ReplaceAllString(s, " ")), " ")
		if len([]rune(cleaned)) < 3 {
			return
		}
		k := strings.ToLower(cleaned)
		if _, ok := seen[k]; ok {
			return
		}
		seen[k] = struct{}{}
		out = append(out, cleaned)
	}
	for _, s := range base {
		add(s)
		if before, _, ok := strings.Cut(s, ":"); ok && len([]rune(strings.TrimSpace(before))) >= 4 {
			add(before)
		}
	}
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

// SearchYummyKodikEpisodes resolves Kodik HLS streams via old.yummyani.me / api.yani.tv.
func SearchYummyKodikEpisodes(ctx context.Context, client *http.Client, titleEn, titleRomaji, titleRu string, malID int64, season, episode int, isAnime, isMovie bool) []YummyKodikEpisodeResult {
	if !isAnime && !isMovie {
		return nil
	}
	queries := appendQueriesWithShortPrefix([]string{titleRomaji, titleEn, titleRu})
	if len(queries) == 0 {
		return nil
	}

	var compareTerms []string
	for _, s := range []string{titleRu, titleEn, titleRomaji} {
		if len([]rune(strings.TrimSpace(s))) >= 3 {
			compareTerms = append(compareTerms, s)
		}
	}

	var animeID int64
	for _, q := range queries {
		var res struct {
			Response []struct {
				AnimeID   int64  `json:"anime_id"`
				Title     string `json:"title"`
				RemoteIDs struct {
					MyAnimeListID int64 `json:"myanimelist_id"`
				} `json:"remote_ids"`
			} `json:"response"`
		}
		if err := doGetJSON(ctx, client, "https://api.yani.tv/search?q="+url.QueryEscape(q), nil, &res); err != nil {
			continue
		}
		if malID > 0 {
			for _, a := range res.Response {
				if a.RemoteIDs.MyAnimeListID == malID && a.AnimeID > 0 {
					animeID = a.AnimeID
					break
				}
			}
		}
		if animeID == 0 {
			for _, a := range res.Response {
				if a.AnimeID == 0 || a.Title == "" || HasWrongSeasonMarker(a.Title, season) {
					continue
				}
				for _, t := range compareTerms {
					if catalog.ComputeTitleSimilarity(t, a.Title) >= 0.45 {
						animeID = a.AnimeID
						break
					}
				}
				if animeID > 0 {
					break
				}
			}
		}
		if animeID > 0 {
			break
		}
	}
	if animeID == 0 {
		return nil
	}

	var videosResp struct {
		Response []struct {
			Number    string `json:"number"`
			IframeURL string `json:"iframe_url"`
			Data      struct {
				Player  string `json:"player"`
				Dubbing string `json:"dubbing"`
			} `json:"data"`
		} `json:"response"`
	}
	if err := doGetJSON(ctx, client, fmt.Sprintf("https://api.yani.tv/anime/%d/videos", animeID), nil, &videosResp); err != nil {
		return nil
	}

	type videoEntry struct {
		iframeURL string
		dubbing   string
	}
	var epMatches []videoEntry
	for _, v := range videosResp.Response {
		if IsAllowedKodikIframe(v.IframeURL) == "" {
			continue
		}
		numStr := strings.TrimSpace(v.Number)
		if isMovie {
			if numStr != "" && numStr != "0" && numStr != "1" {
				continue
			}
		} else {
			epNum, err := strconv.Atoi(numStr)
			if err != nil || epNum != episode {
				continue
			}
		}
		if !IsAllowedKodikTranslation(v.Data.Dubbing) {
			continue
		}
		epMatches = append(epMatches, videoEntry{iframeURL: v.IframeURL, dubbing: v.Data.Dubbing})
	}
	sort.SliceStable(epMatches, func(i, j int) bool {
		return RankKodikTranslation(epMatches[i].dubbing) < RankKodikTranslation(epMatches[j].dubbing)
	})
	if len(epMatches) > 3 {
		epMatches = epMatches[:3]
	}

	results := make([]*YummyKodikEpisodeResult, len(epMatches))
	var wg sync.WaitGroup
	for idx, entry := range epMatches {
		wg.Add(1)
		go func(i int, ve videoEntry) {
			defer wg.Done()
			hls := ResolveKodikDirectHLS(ctx, client, ve.iframeURL, "https://old.yummyani.me/")
			if hls == nil {
				return
			}
			dub := strings.TrimSpace(ve.dubbing)
			if dub == "" {
				dub = "Субтитры"
			}
			isClean := IsCleanOriginalKodikLabel(dub)
			mode := "ru"
			tier := 44 + i*2
			if isClean {
				mode = "none"
				tier = 6 + i
			}
			results[i] = &YummyKodikEpisodeResult{
				ID:           fmt.Sprintf("old-yummy-kodik-%d-e%d-%d", animeID, episode, i),
				URL:          hls.URL,
				Quality:      hls.Quality,
				DubLabel:     dub,
				SubtitleMode: mode,
				TierRank:     tier,
			}
		}(idx, entry)
	}
	wg.Wait()

	var out []YummyKodikEpisodeResult
	for _, r := range results {
		if r != nil {
			out = append(out, *r)
		}
	}
	return out
}

// SearchYummyAnimeTVEpisodes resolves Kodik HLS streams from yummyanime.tv AJAX player slots.
func SearchYummyAnimeTVEpisodes(ctx context.Context, client *http.Client, titleEn, titleRomaji, titleRu string, season, episode int, isAnime, isMovie bool) []YummyKodikEpisodeResult {
	if !isAnime && !isMovie {
		return nil
	}
	queries := appendQueriesWithShortPrefix([]string{titleRu, titleEn, titleRomaji})
	if len(queries) == 0 {
		return nil
	}

	var compareTerms []string
	for _, s := range []string{titleRu, titleEn, titleRomaji} {
		if len([]rune(strings.TrimSpace(s))) >= 3 {
			compareTerms = append(compareTerms, s)
		}
	}

	var best *YummyAnimeTVCard
	bestScore := 0.0
	evalCards := func(body string) {
		for _, item := range ParseYummyAnimeTVSearchHTML(body) {
			if reNSFWBlock.MatchString(item.Title) || HasWrongSeasonMarker(item.Title, season) {
				continue
			}
			slugText := strings.ReplaceAll(reYummySlugTrim.ReplaceAllString(item.Path, ""), "-", " ")
			sim := 0.0
			for _, term := range compareTerms {
				sim = max(sim, catalog.ComputeTitleSimilarity(term, item.Title), catalog.ComputeTitleSimilarity(term, slugText))
			}
			if sim < 0.36 {
				continue
			}
			score := sim * 100
			if season > 1 {
				seasonWordRe := regexp.MustCompile(fmt.Sprintf(`\b%d\b`, season))
				if seasonWordRe.MatchString(item.Title) {
					score += 15
				}
			}
			if best == nil || score > bestScore {
				cardCopy := item
				best = &cardCopy
				bestScore = score
			}
		}
	}

	for _, q := range queries {
		body, err := doPostFormText(ctx, client, "https://yummyanime.tv/engine/ajax/controller.php?mod=search", url.Values{"query": {q}}, map[string]string{
			"Referer":          "https://yummyanime.tv/",
			"X-Requested-With": "XMLHttpRequest",
		})
		if err == nil && body != "" {
			evalCards(body)
		}
		if best != nil && bestScore >= 78 {
			break
		}
	}
	if best == nil && len(queries) > 0 {
		if fullHTML, err := doPostFormText(ctx, client, "https://yummyanime.tv/index.php?do=search", url.Values{
			"do":        {"search"},
			"subaction": {"search"},
			"story":     {queries[0]},
		}, map[string]string{
			"Referer": "https://yummyanime.tv/",
		}); err == nil && fullHTML != "" {
			evalCards(fullHTML)
		}
	}
	if best == nil {
		return nil
	}

	var kodikIframeURL string
	for _, slot := range []int{1, 0} {
		var slotResp struct {
			Status bool `json:"status"`
			Data   struct {
				Src string `json:"src"`
			} `json:"data"`
		}
		endpoint := fmt.Sprintf("https://yummyanime.tv/engine/ajax/controller.php?mod=player&id=%s&slot=%d", url.QueryEscape(best.ID), slot)
		if err := doGetJSON(ctx, client, endpoint, map[string]string{
			"User-Agent":       browserUserAgent,
			"Referer":          "https://yummyanime.tv" + best.Path,
			"X-Requested-With": "XMLHttpRequest",
		}, &slotResp); err != nil {
			continue
		}
		if valid := IsAllowedKodikIframe(slotResp.Data.Src); valid != "" {
			kodikIframeURL = valid
			break
		}
	}
	if kodikIframeURL == "" {
		return nil
	}

	kodikHTML, err := doGetText(ctx, client, kodikIframeURL, map[string]string{"Referer": "https://yummyanime.tv/"})
	if err != nil || kodikHTML == "" {
		return nil
	}
	parsedKodik, err := url.Parse(kodikIframeURL)
	if err != nil {
		return nil
	}
	kodikOrigin := parsedKodik.Scheme + "://" + parsedKodik.Host
	isVideoMovie := strings.HasPrefix(parsedKodik.Path, "/video/")

	trs := ParseKodikTranslationOptions(kodikHTML)
	if len(trs) > 3 {
		trs = trs[:3]
	}
	if len(trs) == 0 {
		return nil
	}

	epOptRe := regexp.MustCompile(fmt.Sprintf(`(?i)<option[^>]*value="%d"[^>]*data-id="(\d+)"[^>]*data-hash="([a-z0-9]+)"`, episode))
	seasonMarker := ""
	if season > 1 {
		seasonMarker = fmt.Sprintf(`class="season-%d"`, season)
	}

	buildKodikTrQuery := func(translationID string) string {
		if translationID == "" {
			return "?translations=false"
		}
		return "?translations=false&only_translations=" + url.QueryEscape(translationID)
	}

	results := make([]*YummyKodikEpisodeResult, len(trs))
	var wg sync.WaitGroup
	for idx, tr := range trs {
		wg.Add(1)
		go func(i int, t KodikTranslationOption) {
			defer wg.Done()
			trQuery := buildKodikTrQuery(t.TranslationID)
			var targetIframe string
			if isVideoMovie || strings.EqualFold(t.MediaType, "video") {
				targetIframe = fmt.Sprintf("%s/video/%s/%s/720p%s", kodikOrigin, t.MediaID, t.MediaHash, trQuery)
			} else {
				serialURL := fmt.Sprintf("%s/serial/%s/%s/720p%s", kodikOrigin, t.MediaID, t.MediaHash, trQuery)
				serialHTML, err := doGetText(ctx, client, serialURL, map[string]string{"Referer": "https://yummyanime.tv/"})
				if err != nil || serialHTML == "" {
					return
				}
				searchArea := serialHTML
				if seasonMarker != "" {
					if idx := strings.Index(serialHTML, seasonMarker); idx != -1 {
						endIdx := strings.Index(serialHTML[idx+len(seasonMarker):], `<div class="season-`)
						if endIdx != -1 {
							searchArea = serialHTML[idx : idx+len(seasonMarker)+endIdx]
						} else {
							searchArea = serialHTML[idx:]
						}
					}
				}
				em := epOptRe.FindStringSubmatch(searchArea)
				if len(em) < 3 && searchArea != serialHTML {
					em = epOptRe.FindStringSubmatch(serialHTML)
				}
				if len(em) >= 3 {
					targetIframe = fmt.Sprintf("%s/seria/%s/%s/720p%s", kodikOrigin, em[1], em[2], trQuery)
				} else if episode <= 1 {
					targetIframe = serialURL
				} else {
					return
				}
			}
			hls := ResolveKodikDirectHLS(ctx, client, targetIframe, "https://yummyanime.tv/")
			if hls == nil {
				return
			}
			label := t.Label
			if label == "" {
				label = "Субтитры"
			}
			isClean := IsCleanOriginalKodikLabel(label)
			mode := "ru"
			tier := 40 + i*2
			if isClean {
				mode = "none"
				tier = 4 + i
			}
			results[i] = &YummyKodikEpisodeResult{
				ID:           fmt.Sprintf("yummytv-kodik-%s-e%d-%d", best.ID, episode, i),
				URL:          hls.URL,
				Quality:      hls.Quality,
				DubLabel:     label,
				SubtitleMode: mode,
				TierRank:     tier,
			}
		}(idx, tr)
	}
	wg.Wait()

	var out []YummyKodikEpisodeResult
	for _, r := range results {
		if r != nil {
			out = append(out, *r)
		}
	}
	return out
}
