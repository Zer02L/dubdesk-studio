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

type YummyKodikEpisodeResult struct {
	ID           string
	URL          string
	Quality      string
	Qualities    []catalog.VideoQualityVariant
	DubLabel     string
	SubtitleMode string // "none" | "ru" | "en"
	TierRank     int
	PlayerTag    string // "Aksor" | "Kodik"
	StreamType   string // "hls" | "mp4"
	Codec        string // "DASH→HLS" | "HLS" | "H.264"
}

type AksorStreamResult struct {
	URL        string
	Quality    string
	Qualities  []catalog.VideoQualityVariant
	StreamType string
	Codec      string
	DubLabel   string
	IsClean    bool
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
	RuYummyAnimeAPIBaseOverride = ""
	AksorBaseURLOverride        = ""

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
	reAksorVideoPath    = regexp.MustCompile(`^/video/([a-zA-Z0-9_-]{8,80})/?$`)
	reAksorVideoID      = regexp.MustCompile(`^[a-zA-Z0-9_-]{8,80}$`)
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
	}
	for _, s := range base {
		if before, _, ok := strings.Cut(s, ":"); ok && len([]rune(strings.TrimSpace(before))) >= 4 {
			add(before)
		}
	}
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}

func ruYummyAPIBaseURL() string {
	if RuYummyAnimeAPIBaseOverride != "" {
		return strings.TrimRight(RuYummyAnimeAPIBaseOverride, "/")
	}
	return "https://ru.yummyani.me/api"
}

func aksorBaseURL() string {
	if AksorBaseURLOverride != "" {
		return strings.TrimRight(AksorBaseURLOverride, "/")
	}
	return "https://player.aksor.tv"
}

// IsAllowedAksorIframe validates an Aksor player embed URL and returns its video ID and normalized URL.
func IsAllowedAksorIframe(rawURL string) (videoID, fullURL string) {
	s := strings.TrimSpace(rawURL)
	if strings.HasPrefix(s, "//") {
		s = "https:" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", ""
	}
	allowed := false
	if AksorBaseURLOverride != "" {
		if ou, oerr := url.Parse(aksorBaseURL()); oerr == nil && strings.EqualFold(u.Host, ou.Host) {
			if strings.EqualFold(u.Scheme, "https") || strings.EqualFold(u.Scheme, ou.Scheme) {
				allowed = true
			}
		}
	}
	if !allowed {
		if !strings.EqualFold(u.Scheme, "https") {
			return "", ""
		}
		host := strings.ToLower(u.Hostname())
		if host != "player.aksor.tv" && !strings.HasSuffix(host, ".aksor.tv") {
			return "", ""
		}
	}
	m := reAksorVideoPath.FindStringSubmatch(u.Path)
	if len(m) < 2 {
		return "", ""
	}
	return m[1], u.String()
}

func isAllowedAksorMediaURL(rawURL string) bool {
	s := strings.TrimSpace(rawURL)
	if strings.HasPrefix(s, "//") {
		s = "https:" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	if AksorBaseURLOverride != "" {
		if ou, oerr := url.Parse(aksorBaseURL()); oerr == nil && strings.EqualFold(u.Host, ou.Host) {
			return strings.EqualFold(u.Scheme, "https") || strings.EqualFold(u.Scheme, ou.Scheme)
		}
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, allowed := range []string{"tut-video.net", "aksor.tv", "yani.tv", "yummyani.me"} {
		if host == allowed || strings.HasSuffix(host, "."+allowed) {
			return true
		}
	}
	return false
}

// ResolveAksorStream fetches player.aksor.tv metadata, rejects voice dubs,
// selects the highest >=720p stream (or 480p fallback), and rejects <480p.
func ResolveAksorStream(ctx context.Context, client *http.Client, videoID, referer string) *AksorStreamResult {
	vid := strings.TrimSpace(videoID)
	if !reAksorVideoID.MatchString(vid) {
		return nil
	}
	base := aksorBaseURL()
	if referer == "" {
		referer = base + "/video/" + vid
	}
	endpoint := fmt.Sprintf("%s/api/video/%s", base, url.PathEscape(vid))
	var resp struct {
		StudioName string `json:"studio_name"`
		IsSubtitle bool   `json:"is_subtitle"`
		Language   string `json:"language"`
		Qualities  struct {
			Q4K   string `json:"q4k"`
			Q2K   string `json:"q2k"`
			Q1080 string `json:"q1080"`
			Q720  string `json:"q720"`
			Q480  string `json:"q480"`
			Q360  string `json:"q360"`
		} `json:"qualities"`
	}
	if err := doGetJSON(ctx, client, endpoint, map[string]string{"Referer": referer}, &resp); err != nil {
		return nil
	}
	studioTrim := strings.TrimSpace(resp.StudioName)
	langTrim := strings.TrimSpace(resp.Language)
	isBlankJP := !resp.IsSubtitle && studioTrim == "" && (strings.EqualFold(langTrim, "jp") || strings.EqualFold(langTrim, "ja"))
	if !resp.IsSubtitle && !isBlankJP && !IsCleanOriginalKodikLabel(resp.StudioName) && !IsAllowedKodikTranslation(resp.StudioName) {
		return nil
	}

	candidates := []struct {
		label  string
		height int
		raw    string
	}{
		{"2160p", 2160, resp.Qualities.Q4K},
		{"1440p", 1440, resp.Qualities.Q2K},
		{"1080p", 1080, resp.Qualities.Q1080},
		{"720p", 720, resp.Qualities.Q720},
		{"480p", 480, resp.Qualities.Q480},
	}

	classifyAksorURL := func(rawURL string) (streamType, codec string) {
		streamType = "mp4"
		codec = "H.264"
		if parsed, err := url.Parse(rawURL); err == nil {
			lowerPath := strings.ToLower(parsed.Path)
			switch {
			case strings.HasSuffix(lowerPath, ".mpd"):
				streamType = "hls"
				codec = "DASH→HLS"
			case strings.HasSuffix(lowerPath, ".m3u8"):
				streamType = "hls"
				codec = "HLS"
			}
		}
		return streamType, codec
	}

	var variants []catalog.VideoQualityVariant
	seenHeights := make(map[int]struct{}, len(candidates))
	seenURLs := make(map[string]struct{}, len(candidates))
	for _, c := range candidates {
		raw := strings.TrimSpace(c.raw)
		if raw == "" {
			continue
		}
		if strings.HasPrefix(raw, "//") {
			raw = "https:" + raw
		}
		if AksorBaseURLOverride == "" {
			raw = catalog.SanitizeHTTPSURL(raw)
		}
		if raw == "" || !isAllowedAksorMediaURL(raw) {
			continue
		}
		if _, dupH := seenHeights[c.height]; dupH {
			continue
		}
		if _, dupU := seenURLs[raw]; dupU {
			continue
		}
		seenHeights[c.height] = struct{}{}
		seenURLs[raw] = struct{}{}
		st, cd := classifyAksorURL(raw)
		variants = append(variants, catalog.VideoQualityVariant{
			Quality:    c.label,
			Height:     c.height,
			StreamURL:  raw,
			StreamType: st,
			Codec:      cd,
		})
	}
	if len(variants) == 0 {
		return nil
	}
	sort.SliceStable(variants, func(i, j int) bool {
		return variants[i].Height > variants[j].Height
	})

	best := variants[0]
	isClean := isBlankJP || (!resp.IsSubtitle && IsCleanOriginalKodikLabel(resp.StudioName))
	dubLabel := studioTrim
	if dubLabel == "" || strings.EqualFold(dubLabel, "subtitles") {
		if isBlankJP {
			dubLabel = "Оригинал"
		} else {
			dubLabel = "Субтитры"
		}
	}

	return &AksorStreamResult{
		URL:        best.StreamURL,
		Quality:    best.Quality,
		Qualities:  variants,
		StreamType: best.StreamType,
		Codec:      best.Codec,
		DubLabel:   dubLabel,
		IsClean:    isClean,
	}
}

func filterResolvedYummyQuality(results []*YummyKodikEpisodeResult) []YummyKodikEpisodeResult {
	var valid []YummyKodikEpisodeResult
	has720Plus := false
	for _, r := range results {
		if r == nil {
			continue
		}
		h := ParseVideoQualityHeight(r.Quality)
		if h > 0 && h < 460 {
			continue
		}
		if h >= 700 {
			has720Plus = true
		}
		valid = append(valid, *r)
	}
	if !has720Plus {
		return valid
	}
	onlyHD := make([]YummyKodikEpisodeResult, 0, len(valid))
	for _, r := range valid {
		h := ParseVideoQualityHeight(r.Quality)
		if h > 0 && h < 700 {
			continue
		}
		onlyHD = append(onlyHD, r)
	}
	return onlyHD
}

type yaniVideoEntry struct {
	Number    string `json:"number"`
	IframeURL string `json:"iframe_url"`
	Data      struct {
		Player  string `json:"player"`
		Dubbing string `json:"dubbing"`
	} `json:"data"`
}

type cachedYaniVideos struct {
	animeID   int64
	videos    []yaniVideoEntry
	expiresAt time.Time
}

type yaniVideosCache struct {
	mu      sync.Mutex
	entries map[string]cachedYaniVideos
}

func newYaniVideosCache() *yaniVideosCache {
	return &yaniVideosCache{entries: make(map[string]cachedYaniVideos)}
}

func (c *yaniVideosCache) get(key string) (int64, []yaniVideoEntry, bool) {
	if c == nil {
		return 0, nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || !time.Now().Before(e.expiresAt) {
		return 0, nil, false
	}
	return e.animeID, e.videos, true
}

func (c *yaniVideosCache) set(key string, animeID int64, videos []yaniVideoEntry) {
	if c == nil || animeID == 0 || len(videos) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= 64 {
		clear(c.entries)
	}
	c.entries[key] = cachedYaniVideos{
		animeID:   animeID,
		videos:    videos,
		expiresAt: time.Now().Add(15 * time.Minute),
	}
}

func findYaniAnimeAndVideos(ctx context.Context, client *http.Client, primaryBase, fallbackBase, titleEn, titleRomaji, titleRu string, malID int64, season int, isAnime, isMovie bool) (int64, []yaniVideoEntry) {
	if !isAnime && !isMovie {
		return 0, nil
	}
	queries := appendQueriesWithShortPrefix([]string{titleRu, titleRomaji, titleEn})
	if len(queries) == 0 {
		return 0, nil
	}

	var compareTerms []string
	for _, s := range []string{titleRu, titleEn, titleRomaji} {
		if len([]rune(strings.TrimSpace(s))) >= 3 {
			compareTerms = append(compareTerms, s)
		}
	}

	doYaniJSON := func(path string, dst any) error {
		err := doGetJSON(ctx, client, primaryBase+path, nil, dst)
		if err != nil && fallbackBase != "" && primaryBase != fallbackBase {
			return doGetJSON(ctx, client, fallbackBase+path, nil, dst)
		}
		return err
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
		if err := doYaniJSON("/search?q="+url.QueryEscape(q), &res); err != nil {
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
			bestSim := 0.0
			for _, a := range res.Response {
				if a.AnimeID == 0 || a.Title == "" || HasWrongSeasonMarker(a.Title, season) || HasUnexpectedSequelWords(a.Title, compareTerms) {
					continue
				}
				for _, t := range compareTerms {
					sim := catalog.ComputeTitleSimilarity(t, a.Title)
					if sim >= 0.45 && sim > bestSim {
						bestSim = sim
						animeID = a.AnimeID
					}
				}
			}
		}
		if animeID > 0 {
			break
		}
	}
	if animeID == 0 {
		return 0, nil
	}

	var videosResp struct {
		Response []yaniVideoEntry `json:"response"`
	}
	if err := doYaniJSON(fmt.Sprintf("/anime/%d/videos", animeID), &videosResp); err != nil {
		return 0, nil
	}
	return animeID, videosResp.Response
}

func matchesYaniEpisodeNumber(numStr string, episode int, isMovie bool) bool {
	trimmed := strings.TrimSpace(numStr)
	if isMovie {
		return trimmed == "" || trimmed == "0" || trimmed == "1"
	}
	epNum, err := strconv.Atoi(trimmed)
	return err == nil && epNum == episode
}

// SearchRuYummyAnimeEpisodes resolves Aksor (1080p CMAF DASH->HLS) and Kodik HLS streams via ru.yummyani.me/api (with api.yani.tv fallback).
func SearchRuYummyAnimeEpisodes(ctx context.Context, client *http.Client, titleEn, titleRomaji, titleRu string, malID int64, season, episode int, isAnime, isMovie bool) []YummyKodikEpisodeResult {
	return searchRuYummyAnimeEpisodesWithCache(ctx, client, nil, titleEn, titleRomaji, titleRu, malID, season, episode, isAnime, isMovie)
}

func searchRuYummyAnimeEpisodesWithCache(ctx context.Context, client *http.Client, cache *yaniVideosCache, titleEn, titleRomaji, titleRu string, malID int64, season, episode int, isAnime, isMovie bool) []YummyKodikEpisodeResult {
	primaryBase := ruYummyAPIBaseURL()
	fallbackBase := ""
	if RuYummyAnimeAPIBaseOverride == "" {
		fallbackBase = "https://api.yani.tv"
	}
	normTitle := catalog.NormalizeTitle(titleRomaji)
	if normTitle == "" {
		normTitle = catalog.NormalizeTitle(titleEn)
	}
	if normTitle == "" {
		normTitle = catalog.NormalizeTitle(titleRu)
	}
	cacheKey := fmt.Sprintf("%s|%d|%s|%d", primaryBase, malID, normTitle, season)
	animeID, videos, ok := cache.get(cacheKey)
	if !ok {
		animeID, videos = findYaniAnimeAndVideos(ctx, client, primaryBase, fallbackBase, titleEn, titleRomaji, titleRu, malID, season, isAnime, isMovie)
		if animeID > 0 && len(videos) > 0 {
			cache.set(cacheKey, animeID, videos)
		}
	}
	if animeID == 0 || len(videos) == 0 {
		return nil
	}

	type videoEntry struct {
		kind      string // "aksor" | "kodik"
		aksorID   string
		iframeURL string
		dubbing   string
		clean     bool
		score     int
	}
	var epMatches []videoEntry
	for _, v := range videos {
		if !matchesYaniEpisodeNumber(v.Number, episode, isMovie) {
			continue
		}
		if !IsAllowedKodikTranslation(v.Data.Dubbing) {
			continue
		}
		clean := IsCleanOriginalKodikLabel(v.Data.Dubbing)
		if aksorID, aksorURL := IsAllowedAksorIframe(v.IframeURL); aksorID != "" {
			sc := RankKodikTranslation(v.Data.Dubbing)
			if !clean {
				sc = 5 // Aksor offers 1080p CMAF DASH, prioritize above 720p Kodik subbed
			}
			epMatches = append(epMatches, videoEntry{
				kind:      "aksor",
				aksorID:   aksorID,
				iframeURL: aksorURL,
				dubbing:   v.Data.Dubbing,
				clean:     clean,
				score:     sc,
			})
		} else if kodikURL := IsAllowedKodikIframe(v.IframeURL); kodikURL != "" {
			epMatches = append(epMatches, videoEntry{
				kind:      "kodik",
				iframeURL: kodikURL,
				dubbing:   v.Data.Dubbing,
				clean:     clean,
				score:     RankKodikTranslation(v.Data.Dubbing),
			})
		}
	}
	if len(epMatches) == 0 {
		return nil
	}

	sort.SliceStable(epMatches, func(i, j int) bool {
		if epMatches[i].clean != epMatches[j].clean {
			return epMatches[i].clean
		}
		return epMatches[i].score < epMatches[j].score
	})
	if len(epMatches) > 4 {
		epMatches = epMatches[:4]
	}

	results := make([]*YummyKodikEpisodeResult, len(epMatches))
	var wg sync.WaitGroup
	for idx, entry := range epMatches {
		wg.Add(1)
		go func(i int, ve videoEntry) {
			defer wg.Done()
			if ve.kind == "aksor" {
				ak := ResolveAksorStream(ctx, client, ve.aksorID, ve.iframeURL)
				if ak == nil {
					return
				}
				dub := strings.TrimSpace(ve.dubbing)
				if dub == "" {
					dub = ak.DubLabel
				}
				mode := "ru"
				tier := 36 + i
				if ak.IsClean || IsCleanOriginalKodikLabel(dub) {
					mode = "none"
					tier = 2 + i
				}
				results[i] = &YummyKodikEpisodeResult{
					ID:           fmt.Sprintf("ru-yummy-aksor-%d-e%d-%d", animeID, episode, i),
					URL:          ak.URL,
					Quality:      ak.Quality,
					Qualities:    ak.Qualities,
					DubLabel:     dub,
					SubtitleMode: mode,
					TierRank:     tier,
					PlayerTag:    "Aksor",
					StreamType:   ak.StreamType,
					Codec:        ak.Codec,
				}
				return
			}

			hls := ResolveKodikDirectHLS(ctx, client, ve.iframeURL, "https://ru.yummyani.me/")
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
			} else if strings.Contains(strings.ToLower(dub), "crunchyroll") {
				tier = 40 + i*2
			}
			results[i] = &YummyKodikEpisodeResult{
				ID:           fmt.Sprintf("ru-yummy-kodik-%d-e%d-%d", animeID, episode, i),
				URL:          hls.URL,
				Quality:      hls.Quality,
				Qualities:    hls.Qualities,
				DubLabel:     dub,
				SubtitleMode: mode,
				TierRank:     tier,
				PlayerTag:    "Kodik",
				StreamType:   "hls",
				Codec:        "HLS",
			}
		}(idx, entry)
	}
	wg.Wait()

	return filterResolvedYummyQuality(results)
}

// SearchYummyKodikEpisodes resolves Kodik HLS streams via old.yummyani.me / api.yani.tv.
func SearchYummyKodikEpisodes(ctx context.Context, client *http.Client, titleEn, titleRomaji, titleRu string, malID int64, season, episode int, isAnime, isMovie bool) []YummyKodikEpisodeResult {
	animeID, videos := findYaniAnimeAndVideos(ctx, client, "https://api.yani.tv", "", titleEn, titleRomaji, titleRu, malID, season, isAnime, isMovie)
	if animeID == 0 || len(videos) == 0 {
		return nil
	}

	type videoEntry struct {
		iframeURL string
		dubbing   string
	}
	var epMatches []videoEntry
	for _, v := range videos {
		if IsAllowedKodikIframe(v.IframeURL) == "" {
			continue
		}
		if !matchesYaniEpisodeNumber(v.Number, episode, isMovie) {
			continue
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
				Qualities:    hls.Qualities,
				DubLabel:     dub,
				SubtitleMode: mode,
				TierRank:     tier,
				PlayerTag:    "Kodik",
				StreamType:   "hls",
				Codec:        "HLS",
			}
		}(idx, entry)
	}
	wg.Wait()

	return filterResolvedYummyQuality(results)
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
			if reNSFWBlock.MatchString(item.Title) || HasWrongSeasonMarker(item.Title, season) || HasUnexpectedSequelWords(item.Title, compareTerms) {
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
	for _, slot := range []int{1, 0, 2} {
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
				switch {
				case len(em) >= 3:
					targetIframe = fmt.Sprintf("%s/seria/%s/%s/720p%s", kodikOrigin, em[1], em[2], trQuery)
				case episode <= 1:
					targetIframe = serialURL
				default:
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
				Qualities:    hls.Qualities,
				DubLabel:     label,
				SubtitleMode: mode,
				TierRank:     tier,
				PlayerTag:    "Kodik",
				StreamType:   "hls",
				Codec:        "HLS",
			}
		}(idx, tr)
	}
	wg.Wait()

	return filterResolvedYummyQuality(results)
}
