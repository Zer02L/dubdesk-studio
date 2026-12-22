package providers

import (
	"context"
	"fmt"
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

const animeJoyMirrorEnvHosts = "DUBDESK_ANIMEJOY_MIRRORS"

var defaultAnimeJoyMirrorHosts = []string{
	"animejoy.ru",
	"animejoya.ru",
	"animejoy.su",
	"ajsub.ru",
	"ajsubs.ru",
}

// AnimeJoyMirrorHosts returns validated AnimeJoy mirror hostnames configured via
// DUBDESK_ANIMEJOY_MIRRORS, falling back to the known AnimeJoy mirror domains.
func AnimeJoyMirrorHosts() []string {
	raw := strings.TrimSpace(os.Getenv(animeJoyMirrorEnvHosts))
	if raw == "" {
		return append([]string(nil), defaultAnimeJoyMirrorHosts...)
	}
	seen := make(map[string]struct{})
	var hosts []string
	for _, part := range strings.Split(raw, ",") {
		h := strings.ToLower(strings.TrimSpace(part))
		h = strings.TrimPrefix(h, "https://")
		h = strings.TrimPrefix(h, "http://")
		h = strings.TrimSuffix(h, "/")
		if h == "" || strings.ContainsAny(h, "/?&# ") {
			continue
		}
		if strings.Count(h, ".") < 1 || strings.HasPrefix(h, ".") || strings.HasSuffix(h, ".") {
			continue
		}
		if _, dup := seen[h]; dup {
			continue
		}
		seen[h] = struct{}{}
		hosts = append(hosts, h)
	}
	if len(hosts) == 0 {
		return append([]string(nil), defaultAnimeJoyMirrorHosts...)
	}
	return hosts
}

type JoySiteEpisodeResult struct {
	ID          string
	Kind        string // "mp4" | "hls"
	URL         string
	Quality     string
	Qualities   []catalog.VideoQualityVariant
	PlayerLabel string
	AnimeTitle  string
	SiteHost    string
	TierRank    int
}

var cyrHomoglyphMap = map[rune]rune{
	'a': 'а', 'A': 'А',
	'c': 'с', 'C': 'С',
	'e': 'е', 'E': 'Е',
	'o': 'о', 'O': 'О',
	'p': 'р', 'P': 'Р',
	'x': 'х', 'X': 'Х',
	'y': 'у', 'Y': 'У',
	'k': 'к', 'K': 'К',
	'm': 'м', 'M': 'М',
	't': 'т', 'T': 'Т',
	'h': 'н', 'H': 'Н',
	'b': 'в', 'B': 'В',
}

var (
	reHasCyrillic    = regexp.MustCompile(`[а-яёА-ЯЁ]`)
	reMixedWord      = regexp.MustCompile(`[а-яёА-ЯЁa-zA-Z]+`)
	reJoySeasonRu    = regexp.MustCompile(`(?i)(\d+)\s*сезон`)
	reJoySeasonSlug  = regexp.MustCompile(`(?i)(\d+)\s*sezon`)
	reSquareBrackets = regexp.MustCompile(`\[[^\]]*\]`)
	reParenSeason    = regexp.MustCompile(`(?i)\(\d+\s*сезон\)`)
	rePlaylistLiTab  = regexp.MustCompile(`(?is)<li\s+([^>]*data-id="([^"]+)"[^>]*)>(.*?)</li>`)
	rePlaylistLiFile = regexp.MustCompile(`(?is)<li\s+([^>]*data-file="([^"]+)"[^>]*)>(.*?)</li>`)
	reDataIDAttr     = regexp.MustCompile(`(?i)data-id="([^"]+)"`)
	reJoyNonEpisode  = regexp.MustCompile(`(?i)\b(?:ova|special|спэшл|ова|трейлер|pv)\b`)
	reJoyEpSeria     = regexp.MustCompile(`(?i)(?:^|\s)0?(\d{1,3})\s*сери`)
	reJoyEpNumeric   = regexp.MustCompile(`^0?(\d{1,3})$`)
	reJoyCard        = regexp.MustCompile(`(?is)<h2[^>]*class="[^"]*ntitle[^"]*"[^>]*>.*?<a[^>]*href="((?:https?://[^"/]+)?/[^"]+/(\d+)-[^"]+\.html)"[^>]*>(.*?)</a>`)
	reJoySlugTrim    = regexp.MustCompile(`^\d+-|\.html$`)
)

func normalizeCyrillicHomoglyphs(text string) string {
	if !reHasCyrillic.MatchString(text) {
		return text
	}
	return reMixedWord.ReplaceAllStringFunc(text, func(word string) string {
		if !reHasCyrillic.MatchString(word) {
			return word
		}
		var b strings.Builder
		b.Grow(len(word))
		for _, r := range word {
			if repl, ok := cyrHomoglyphMap[r]; ok {
				b.WriteRune(repl)
			} else {
				b.WriteRune(r)
			}
		}
		return b.String()
	})
}

func resolveFsstDirectMP4s(ctx context.Context, client *http.Client, embedURL, referer string) []PlayerJSQuality {
	if !strings.HasPrefix(embedURL, "https://fsst.online/") {
		return nil
	}
	html, err := doGetText(ctx, client, embedURL, map[string]string{"Referer": referer})
	if err != nil || html == "" {
		return nil
	}
	return ParsePlayerJSQualityUrls(html)
}

// SearchJoySiteEpisodes scrapes OtakuJoy / AnimeJoy search + AJAX playlists + PlayerJS/AllVideo/Kodik streams.
func SearchJoySiteEpisodes(ctx context.Context, client *http.Client, siteHost, siteName, titleEn, titleRomaji, titleRu string, season, episode int, isAnime bool) []JoySiteEpisodeResult {
	if !isAnime {
		return nil
	}
	origin := "https://" + siteHost
	clean := func(s string) string {
		return strings.Join(strings.Fields(rePunctClean.ReplaceAllString(s, " ")), " ")
	}
	seenQ := make(map[string]struct{})
	var queries []string
	for _, s := range []string{clean(titleRomaji), clean(titleRu), clean(titleEn)} {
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

	type newsCand struct {
		newsID string
		title  string
		url    string
		score  float64
	}
	var cands []newsCand
	seenNews := make(map[string]struct{})

	for _, q := range queries {
		body, err := doGetText(ctx, client, fmt.Sprintf("%s/index.php?do=search&subaction=search&story=%s", origin, url.QueryEscape(q)), nil)
		if err != nil || body == "" {
			continue
		}
		matches := reJoyCard.FindAllStringSubmatch(body, -1)
		for _, m := range matches {
			rawHref := m[1]
			newsID := m[2]
			if _, ok := seenNews[newsID]; ok {
				continue
			}
			seenNews[newsID] = struct{}{}

			pageURL := rawHref
			if strings.HasPrefix(rawHref, "/") {
				pageURL = origin + rawHref
			} else if parsedHref, err := url.Parse(rawHref); err == nil && parsedHref.Path != "" {
				pageURL = origin + parsedHref.EscapedPath()
			}

			rawTitle := decodeBasicHTML(reHTMLTags.ReplaceAllString(m[3], ""))
			normTitle := normalizeCyrillicHomoglyphs(rawTitle)
			slugPart := pageURL
			if idx := strings.LastIndexByte(pageURL, '/'); idx != -1 {
				slugPart = pageURL[idx+1:]
			}
			slugPart = reJoySlugTrim.ReplaceAllString(slugPart, "")
			slugText := strings.ReplaceAll(slugPart, "-", " ")

			if reNSFWBlock.MatchString(normTitle) {
				continue
			}
			pageSeason := 1
			if sm := reJoySeasonRu.FindStringSubmatch(normTitle); len(sm) > 1 {
				pageSeason, _ = strconv.Atoi(sm[1])
			} else if sm := reJoySeasonSlug.FindStringSubmatch(slugText); len(sm) > 1 {
				pageSeason, _ = strconv.Atoi(sm[1])
			}
			if season > 0 && pageSeason != season {
				continue
			}

			cleanDisplay := strings.TrimSpace(reParenSeason.ReplaceAllString(reSquareBrackets.ReplaceAllString(normTitle, ""), ""))
			if HasUnexpectedSequelWords(cleanDisplay, compareTerms) {
				continue
			}
			bestSim := 0.0
			for _, term := range compareTerms {
				bestSim = max(bestSim, catalog.ComputeTitleSimilarity(term, cleanDisplay), catalog.ComputeTitleSimilarity(term, slugText))
			}
			score := bestSim
			if score == 0 && len(matches) == 1 {
				score = 0.55
			}
			if score >= 0.32 {
				cands = append(cands, newsCand{newsID: newsID, title: cleanDisplay, url: pageURL, score: score})
			}
		}
		highMatch := false
		for _, c := range cands {
			if c.score >= 0.85 {
				highMatch = true
				break
			}
		}
		if highMatch {
			break
		}
	}
	if len(cands) == 0 {
		return nil
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].score > cands[j].score })
	matched := cands[0]

	var plResp struct {
		Success  bool   `json:"success"`
		Response string `json:"response"`
	}
	plURL := fmt.Sprintf("%s/engine/ajax/playlists.php?news_id=%s&xfield=playlist&time=%d", origin, url.QueryEscape(matched.newsID), time.Now().UnixMilli())
	if err := doGetJSON(ctx, client, plURL, map[string]string{
		"User-Agent":       browserUserAgent,
		"Referer":          matched.url,
		"X-Requested-With": "XMLHttpRequest",
	}, &plResp); err != nil || !plResp.Success || plResp.Response == "" {
		return nil
	}
	playlistHTML := plResp.Response

	tabNameByID := make(map[string]string)
	for _, m := range rePlaylistLiTab.FindAllStringSubmatch(playlistHTML, -1) {
		attrs := m[1]
		id := m[2]
		label := decodeBasicHTML(reHTMLTags.ReplaceAllString(m[3], ""))
		if !strings.Contains(attrs, "data-file=") {
			tabNameByID[id] = label
		}
	}

	type epEntry struct {
		tabID      string
		playerName string
		file       string
		label      string
	}
	var epEntries []epEntry
	for _, m := range rePlaylistLiFile.FindAllStringSubmatch(playlistHTML, -1) {
		attrs := m[1]
		file := m[2]
		label := decodeBasicHTML(reHTMLTags.ReplaceAllString(m[3], ""))
		tabID := ""
		if tm := reDataIDAttr.FindStringSubmatch(attrs); len(tm) > 1 {
			tabID = tm[1]
		}
		playerName := tabNameByID[tabID]
		if playerName == "" {
			playerName = siteName
		}
		if reJoyNonEpisode.MatchString(label) {
			continue
		}
		epNum := 0
		if em := reJoyEpSeria.FindStringSubmatch(label); len(em) > 1 {
			epNum, _ = strconv.Atoi(em[1])
		} else if em := reJoyEpNumeric.FindStringSubmatch(label); len(em) > 1 {
			epNum, _ = strconv.Atoi(em[1])
		}
		if epNum != episode {
			continue
		}
		epEntries = append(epEntries, epEntry{tabID: tabID, playerName: playerName, file: file, label: label})
	}
	if len(epEntries) == 0 {
		return nil
	}

	var out []JoySiteEpisodeResult
	seenURLs := make(map[string]struct{})
	rankOffset := 0
	if siteName != "OtakuJoy" {
		rankOffset = 2
	}

	pushQualityMP4s := func(qualities []PlayerJSQuality, idPrefix, playerTitle string, baseRank1080, baseRank720 int) {
		allSelectable := CollectPlayerJSQualities(qualities)
		variants := make([]catalog.VideoQualityVariant, 0, len(allSelectable))
		for _, sq := range allSelectable {
			h := ParseVideoQualityHeight(sq.Quality)
			if h == 0 {
				h = ParseVideoQualityHeight(sq.URL)
			}
			variants = append(variants, catalog.VideoQualityVariant{
				Quality:    sq.Quality,
				Height:     h,
				StreamURL:  sq.URL,
				StreamType: "mp4",
				Codec:      "H.264",
			})
		}
		qualities = FilterPlayerJSQualities(qualities)
		for i := 0; i < len(qualities) && i < 2; i++ {
			q := qualities[i]
			if _, dup := seenURLs[q.URL]; dup {
				continue
			}
			seenURLs[q.URL] = struct{}{}
			qNum := ParseVideoQualityHeight(q.Quality)
			if qNum == 0 {
				qNum = ParseVideoQualityHeight(q.URL)
			}
			if qNum == 0 {
				qNum = 720
			}
			tier := baseRank720
			if qNum >= 1080 {
				tier = baseRank1080
			}
			out = append(out, JoySiteEpisodeResult{
				ID:          fmt.Sprintf("%s-%s", idPrefix, q.Quality),
				Kind:        "mp4",
				URL:         q.URL,
				Quality:     q.Quality,
				Qualities:   variants,
				PlayerLabel: fmt.Sprintf("%s · %s (%s)", siteName, playerTitle, q.Quality),
				AnimeTitle:  matched.title,
				SiteHost:    siteHost,
				TierRank:    tier + rankOffset,
			})
		}
	}

	for _, entry := range epEntries {
		if !strings.Contains(entry.file, ".mp4") {
			continue
		}
		pushQualityMP4s(
			ParsePlayerJSQualityUrls(entry.file),
			fmt.Sprintf("%s-%s-e%d", strings.ToLower(siteName), matched.newsID, episode),
			entry.playerName,
			96,
			104,
		)
	}

	if len(out) == 0 {
		for _, entry := range epEntries {
			if strings.Contains(entry.file, "fsst.online/embed/") {
				fullEmbed := entry.file
				if strings.HasPrefix(fullEmbed, "//") {
					fullEmbed = "https:" + fullEmbed
				}
				quals := resolveFsstDirectMP4s(ctx, client, fullEmbed, origin+"/")
				pushQualityMP4s(
					quals,
					fmt.Sprintf("%s-allvideo-%s-e%d", strings.ToLower(siteName), matched.newsID, episode),
					"AllVideo",
					98,
					106,
				)
				break
			}
		}
	}

	if len(out) == 0 {
		for _, entry := range epEntries {
			if strings.Contains(entry.file, "kodik") {
				hls := ResolveKodikDirectHLS(ctx, client, entry.file, origin+"/")
				if hls != nil {
					if _, dup := seenURLs[hls.URL]; !dup {
						seenURLs[hls.URL] = struct{}{}
						out = append(out, JoySiteEpisodeResult{
							ID:          fmt.Sprintf("%s-kodik-%s-e%d", strings.ToLower(siteName), matched.newsID, episode),
							Kind:        "hls",
							URL:         hls.URL,
							Quality:     hls.Quality,
							Qualities:   hls.Qualities,
							PlayerLabel: fmt.Sprintf("%s · Kodik (%s HLS)", siteName, hls.Quality),
							AnimeTitle:  matched.title,
							SiteHost:    siteHost,
							TierRank:    112 + rankOffset,
						})
					}
				}
				break
			}
		}
	}
	return out
}

// SearchAnimeJoyMirrorsEpisodes fans out across configured AnimeJoy mirrors concurrently
// and merges unique streams in mirror priority order.
func SearchAnimeJoyMirrorsEpisodes(ctx context.Context, client *http.Client, titleEn, titleRomaji, titleRu string, season, episode int, isAnime bool) []JoySiteEpisodeResult {
	if !isAnime {
		return nil
	}
	hosts := AnimeJoyMirrorHosts()
	if len(hosts) == 0 {
		return nil
	}

	perHost := make([][]JoySiteEpisodeResult, len(hosts))
	var wg sync.WaitGroup
	for i, host := range hosts {
		wg.Add(1)
		go func(idx int, h string) {
			defer wg.Done()
			perHost[idx] = SearchJoySiteEpisodes(ctx, client, h, "AnimeJoy", titleEn, titleRomaji, titleRu, season, episode, isAnime)
		}(i, host)
	}
	wg.Wait()

	var out []JoySiteEpisodeResult
	seenURLs := make(map[string]struct{})
	for _, list := range perHost {
		for _, item := range list {
			if _, dup := seenURLs[item.URL]; dup {
				continue
			}
			seenURLs[item.URL] = struct{}{}
			out = append(out, item)
		}
	}
	return out
}
