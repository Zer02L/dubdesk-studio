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

var (
	reYummyCard       = regexp.MustCompile(`(?is)<a[^>]*href="(/\d+-[^"]+\.html)"[^>]*class="[^"]*fast-search-result-item[^"]*"[^>]*>(.*?)</a>`)
	reYummyCardID     = regexp.MustCompile(`^/(\d+)-`)
	reYummyBoldTitle  = regexp.MustCompile(`(?is)<b>(.*?)</b>`)
	reYummySlugTrim   = regexp.MustCompile(`^/\d+-|\.html$`)
	reYummyDubOption  = regexp.MustCompile(`(?i)<option[^>]*data-media-id="(\d+)"[^>]*data-media-hash="([a-z0-9]+)"[^>]*>([^<]+)</option>`)
	reYummyEpCountTag = regexp.MustCompile(`(?i)\(\d+\s*эп\.?\)`)
)

// ParseYummyAnimeTVSearchHTML parses fast-search HTML fragments from yummyanime.tv.
func ParseYummyAnimeTVSearchHTML(rawHTML string) []YummyAnimeTVCard {
	var results []YummyAnimeTVCard
	seen := make(map[string]struct{})
	for _, m := range reYummyCard.FindAllStringSubmatch(rawHTML, -1) {
		relPath := m[1]
		body := m[2]
		idMatch := reYummyCardID.FindStringSubmatch(relPath)
		if len(idMatch) < 2 {
			continue
		}
		id := idMatch[1]
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		titleRaw := ""
		if bm := reYummyBoldTitle.FindStringSubmatch(body); len(bm) > 1 {
			titleRaw = decodeBasicHTML(reHTMLTags.ReplaceAllString(bm[1], ""))
		}
		if titleRaw == "" {
			continue
		}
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
	return results
}

// SearchYummyKodikEpisodes resolves Kodik HLS streams via old.yummyani.me / api.yani.tv.
func SearchYummyKodikEpisodes(ctx context.Context, client *http.Client, titleEn, titleRomaji, titleRu string, malID int64, season, episode int, isAnime bool) []YummyKodikEpisodeResult {
	if !isAnime {
		return nil
	}
	seenQ := make(map[string]struct{})
	var queries []string
	for _, s := range []string{titleRomaji, titleEn, titleRu} {
		s = strings.TrimSpace(s)
		if len([]rune(s)) < 3 {
			continue
		}
		k := strings.ToLower(s)
		if _, ok := seenQ[k]; ok {
			continue
		}
		seenQ[k] = struct{}{}
		queries = append(queries, s)
	}
	if len(queries) == 0 {
		return nil
	}
	if len(queries) > 2 {
		queries = queries[:2]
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
		if v.IframeURL == "" || !strings.Contains(v.IframeURL, "kodik") {
			continue
		}
		epNum, err := strconv.Atoi(strings.TrimSpace(v.Number))
		if err != nil || epNum != episode {
			continue
		}
		if !IsAllowedKodikTranslation(v.Data.Dubbing) {
			continue
		}
		epMatches = append(epMatches, videoEntry{iframeURL: v.IframeURL, dubbing: v.Data.Dubbing})
	}
	sort.Slice(epMatches, func(i, j int) bool {
		return RankKodikTranslation(epMatches[i].dubbing) < RankKodikTranslation(epMatches[j].dubbing)
	})
	if len(epMatches) > 2 {
		epMatches = epMatches[:2]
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
			tier := 108 + i*4
			if isClean {
				mode = "none"
				tier = 24 + i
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
	seenQ := make(map[string]struct{})
	var queries []string
	for _, s := range []string{titleRu, titleEn, titleRomaji} {
		cleaned := strings.Join(strings.Fields(rePunctClean.ReplaceAllString(s, " ")), " ")
		if len([]rune(cleaned)) < 3 {
			continue
		}
		k := strings.ToLower(cleaned)
		if _, ok := seenQ[k]; ok {
			continue
		}
		seenQ[k] = struct{}{}
		queries = append(queries, cleaned)
	}
	if len(queries) == 0 {
		return nil
	}
	if len(queries) > 2 {
		queries = queries[:2]
	}

	var compareTerms []string
	for _, s := range []string{titleRu, titleEn, titleRomaji} {
		if len([]rune(strings.TrimSpace(s))) >= 3 {
			compareTerms = append(compareTerms, s)
		}
	}

	var best *YummyAnimeTVCard
	bestScore := 0.0
	for _, q := range queries {
		body, err := doPostFormText(ctx, client, "https://yummyanime.tv/engine/ajax/controller.php?mod=search", url.Values{"query": {q}}, map[string]string{
			"Referer":          "https://yummyanime.tv/",
			"X-Requested-With": "XMLHttpRequest",
		})
		if err != nil || body == "" {
			continue
		}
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
		if best != nil && bestScore >= 78 {
			break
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

	type trMatch struct {
		mediaID   string
		mediaHash string
		label     string
	}
	var trs []trMatch
	for _, m := range reYummyDubOption.FindAllStringSubmatch(kodikHTML, -1) {
		label := strings.TrimSpace(reYummyEpCountTag.ReplaceAllString(m[3], ""))
		if !IsAllowedKodikTranslation(label) {
			continue
		}
		trs = append(trs, trMatch{mediaID: m[1], mediaHash: m[2], label: label})
	}
	sort.Slice(trs, func(i, j int) bool {
		return RankKodikTranslation(trs[i].label) < RankKodikTranslation(trs[j].label)
	})
	if len(trs) > 2 {
		trs = trs[:2]
	}
	if len(trs) == 0 {
		return nil
	}

	epOptRe := regexp.MustCompile(fmt.Sprintf(`(?i)<option[^>]*value="%d"[^>]*data-id="(\d+)"[^>]*data-hash="([a-z0-9]+)"`, episode))
	results := make([]*YummyKodikEpisodeResult, len(trs))
	var wg sync.WaitGroup
	for idx, tr := range trs {
		wg.Add(1)
		go func(i int, t trMatch) {
			defer wg.Done()
			var targetIframe string
			if isVideoMovie {
				targetIframe = fmt.Sprintf("%s/video/%s/%s/720p", kodikOrigin, t.mediaID, t.mediaHash)
			} else {
				serialURL := fmt.Sprintf("%s/serial/%s/%s/720p", kodikOrigin, t.mediaID, t.mediaHash)
				serialHTML, err := doGetText(ctx, client, serialURL, map[string]string{"Referer": "https://yummyanime.tv/"})
				if err != nil || serialHTML == "" {
					return
				}
				em := epOptRe.FindStringSubmatch(serialHTML)
				if len(em) < 3 {
					return
				}
				targetIframe = fmt.Sprintf("%s/seria/%s/%s/720p", kodikOrigin, em[1], em[2])
			}
			hls := ResolveKodikDirectHLS(ctx, client, targetIframe, "https://yummyanime.tv/")
			if hls == nil {
				return
			}
			label := t.label
			if label == "" {
				label = "Субтитры"
			}
			isClean := IsCleanOriginalKodikLabel(label)
			mode := "ru"
			tier := 110 + i*4
			if isClean {
				mode = "none"
				tier = 26 + i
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
