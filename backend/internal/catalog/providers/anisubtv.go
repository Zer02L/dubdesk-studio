package providers

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

type AnisubTvSubtitleTrack struct {
	Lang   string
	URL    string
	RawTag string
}

type AnisubTvEpisodeResult struct {
	Slug         string
	Category     string
	Title        string
	EpisodeTitle string
	VideoURL     string
	Kind         string // "mp4" | "hls"
	Quality      string
	Qualities    []catalog.VideoQualityVariant
	Subtitles    []AnisubTvSubtitleTrack
}

var (
	reAnisubCard       = regexp.MustCompile(`(?is)<div[^>]*class="[^"]*img-portfolio[^"]*"[^>]*>(.*?)</div>`)
	reAnisubHref       = regexp.MustCompile(`(?i)href="(/(anime|movie|dorama)/([a-z0-9_-]+))"`)
	reAnisubImgAlt     = regexp.MustCompile(`(?i)<img[^>]*alt="([^"]*)"`)
	reAnisubH3Link     = regexp.MustCompile(`(?is)<h3[^>]*>.*?<a[^>]*>(.*?)</a>`)
	reHTMLTags         = regexp.MustCompile(`<[^>]+>`)
	reAnisubActiveEpA  = regexp.MustCompile(`(?i)data-episode="(\d+)"[^>]*class="[^"]*active[^"]*"`)
	reAnisubActiveEpB  = regexp.MustCompile(`(?i)class="[^"]*active[^"]*"[^>]*data-episode="(\d+)"`)
	reAnisubFileSpec   = regexp.MustCompile(`(?i)file\s*:\s*["']([^"']+)["']`)
	reAnisubSubPush    = regexp.MustCompile(`(?i)subs\.push\(\s*["']\[([a-z0-9_-]+)\](https://[^"']+)["']\s*\)`)
	reAnisubEpTitleTag = regexp.MustCompile(`(?is)<h2[^>]*id="episode_title"[^>]*>(.*?)</h2>`)
	rePunctClean       = regexp.MustCompile(`["'«»「」『』:!?()]`)
)

func isAllowedAnisubMediaURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "anisub.watchflix.tech" ||
		strings.HasSuffix(host, ".watchflix.tech") ||
		host == "anisub.tv" ||
		strings.HasSuffix(host, ".anisub.tv")
}

func decodeBasicHTML(raw string) string {
	s := html.UnescapeString(raw)
	return strings.Join(strings.Fields(s), " ")
}

// SearchAnisubTvEpisode searches AniSub.tv for clean RAW H.264 video + synced VTT subtitles.
func SearchAnisubTvEpisode(ctx context.Context, client *http.Client, titleEn, titleRomaji, titleRu, titleJa string, season, episode int, isAnime, isMovie bool) *AnisubTvEpisodeResult {
	if !isAnime && !isMovie {
		return nil
	}
	clean := func(s string) string {
		return strings.Join(strings.Fields(rePunctClean.ReplaceAllString(s, " ")), " ")
	}
	shortEn := clean(titleEn)
	if before, _, ok := strings.Cut(titleEn, ":"); ok {
		shortEn = clean(before)
	}

	seenQ := make(map[string]struct{})
	var queries []string
	for _, q := range []string{clean(titleRomaji), shortEn, clean(titleEn), clean(titleRu)} {
		if len([]rune(q)) < 3 {
			continue
		}
		k := strings.ToLower(q)
		if _, ok := seenQ[k]; ok {
			continue
		}
		seenQ[k] = struct{}{}
		queries = append(queries, q)
	}
	if len(queries) == 0 {
		return nil
	}
	if len(queries) > 3 {
		queries = queries[:3]
	}

	var compareTerms []string
	for _, t := range []string{titleEn, shortEn, titleRomaji, titleRu, titleJa} {
		if strings.TrimSpace(t) != "" && len([]rune(strings.TrimSpace(t))) >= 2 {
			compareTerms = append(compareTerms, t)
		}
	}

	type cardCand struct {
		path     string
		category string
		slug     string
		title    string
		score    float64
	}
	var candidates []cardCand
	seenPaths := make(map[string]struct{})
	headers := map[string]string{"Accept": "text/html,application/xhtml+xml,*/*"}

	for _, q := range queries {
		body, err := doGetText(ctx, client, "https://anisub.tv/search?s="+url.QueryEscape(q), headers)
		if err != nil || body == "" {
			continue
		}
		for _, m := range reAnisubCard.FindAllStringSubmatch(body, -1) {
			block := m[1]
			hm := reAnisubHref.FindStringSubmatch(block)
			if len(hm) < 4 {
				continue
			}
			relPath := hm[1]
			category := strings.ToLower(hm[2])
			slug := hm[3]
			if _, ok := seenPaths[relPath]; ok {
				continue
			}
			seenPaths[relPath] = struct{}{}
			if isAnime && !isMovie && category == "dorama" {
				continue
			}

			alt := ""
			if am := reAnisubImgAlt.FindStringSubmatch(block); len(am) > 1 {
				alt = decodeBasicHTML(am[1])
			}
			h3Title := ""
			if h3m := reAnisubH3Link.FindStringSubmatch(block); len(h3m) > 1 {
				h3Title = decodeBasicHTML(reHTMLTags.ReplaceAllString(h3m[1], ""))
			}
			slugWords := strings.NewReplacer("-", " ", "_", " ").Replace(slug)
			combined := alt + " " + h3Title + " " + slugWords

			if reNSFWBlock.MatchString(combined) || HasWrongSeasonMarker(combined, season) || HasUnexpectedSequelWords(alt, compareTerms) || HasUnexpectedSequelWords(h3Title, compareTerms) {
				continue
			}

			sim := 0.0
			for _, term := range compareTerms {
				if titleJa != "" && h3Title != "" && strings.Contains(h3Title, titleJa) {
					sim = max(sim, 0.96)
				}
				sim = max(sim,
					catalog.ComputeTitleSimilarity(term, alt),
					catalog.ComputeTitleSimilarity(term, h3Title),
					catalog.ComputeTitleSimilarity(term, slugWords),
				)
			}
			if sim < 0.38 {
				continue
			}
			score := sim * 100
			if isMovie {
				if category == "movie" {
					score += 14
				}
			} else {
				switch category {
				case "anime":
					score += 16
				case "movie":
					score -= 18
				}
			}
			if season > 1 {
				seasonSlugRe := regexp.MustCompile(fmt.Sprintf(`(?i)(?:season|s|part|сезон)?[\s_-]*%d$`, season))
				if seasonSlugRe.MatchString(slug) {
					score += 18
				}
			}
			title := alt
			if title == "" {
				title = h3Title
			}
			if title == "" {
				title = slugWords
			}
			candidates = append(candidates, cardCand{
				path:     relPath,
				category: category,
				slug:     slug,
				title:    title,
				score:    score,
			})
		}
		highMatch := false
		for _, c := range candidates {
			if c.score >= 85 {
				highMatch = true
				break
			}
		}
		if highMatch {
			break
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].score > candidates[j].score })
	matched := candidates[0]

	epURL := "https://anisub.tv" + matched.path
	if matched.category != "movie" {
		epURL = fmt.Sprintf("https://anisub.tv%s/%d", matched.path, episode)
	}
	epHTML, _ := doGetText(ctx, client, epURL, headers)
	if epHTML == "" && matched.category != "movie" && episode == 1 {
		epHTML, _ = doGetText(ctx, client, "https://anisub.tv"+matched.path, headers)
	}
	if epHTML == "" {
		return nil
	}

	if matched.category != "movie" {
		activeEp := 0
		if am := reAnisubActiveEpA.FindStringSubmatch(epHTML); len(am) > 1 {
			activeEp, _ = strconv.Atoi(am[1])
		} else if am := reAnisubActiveEpB.FindStringSubmatch(epHTML); len(am) > 1 {
			activeEp, _ = strconv.Atoi(am[1])
		}
		if activeEp > 0 && activeEp != episode {
			return nil
		}
	}

	rawSpec := ""
	if fm := reAnisubFileSpec.FindStringSubmatch(epHTML); len(fm) > 1 {
		rawSpec = decodeBasicHTML(fm[1])
	}
	videoURL := ""
	quality := "720p"
	kind := "mp4"
	var qualityVariants []catalog.VideoQualityVariant
	if rawSpec != "" {
		parsed := ParsePlayerJSQualityUrls(rawSpec)
		var qualities []PlayerJSQuality
		for _, q := range parsed {
			if isAllowedAnisubMediaURL(q.URL) {
				qualities = append(qualities, q)
			}
		}
		collected := CollectPlayerJSQualities(qualities)
		if len(collected) > 0 {
			videoURL = collected[0].URL
			quality = collected[0].Quality
			for _, cq := range collected {
				h := ParseVideoQualityHeight(cq.Quality)
				if h == 0 {
					h = ParseVideoQualityHeight(cq.URL)
				}
				qualityVariants = append(qualityVariants, catalog.VideoQualityVariant{
					Quality:    cq.Quality,
					Height:     h,
					StreamURL:  cq.URL,
					StreamType: "mp4",
					Codec:      "H.264",
				})
			}
		} else if len(parsed) == 0 && isAllowedAnisubMediaURL(rawSpec) {
			h := ParseVideoQualityHeight(rawSpec)
			if h > 0 && h < 460 {
				return nil
			}
			videoURL = rawSpec
			if strings.Contains(strings.ToLower(rawSpec), ".m3u8") {
				kind = "hls"
			}
			if lbl := NormalizeHeightToQualityLabel(h); lbl != "" {
				quality = lbl
			} else {
				quality = "HD"
			}
		}
	}
	if videoURL == "" {
		return nil
	}

	subs := make([]AnisubTvSubtitleTrack, 0)
	seenSubs := make(map[string]struct{})
	for _, sm := range reAnisubSubPush.FindAllStringSubmatch(epHTML, -1) {
		rawTag := strings.ToLower(sm[1])
		subURL := decodeBasicHTML(sm[2])
		if !isAllowedAnisubMediaURL(subURL) || strings.Contains(rawTag, "-") {
			continue
		}
		if _, dup := seenSubs[subURL]; dup {
			continue
		}
		var lang string
		switch rawTag {
		case "ru", "rus":
			lang = "ru"
		case "en", "eng":
			lang = "en"
		case "jp", "ja", "jpn":
			lang = "ja"
		default:
			continue
		}
		seenSubs[subURL] = struct{}{}
		subs = append(subs, AnisubTvSubtitleTrack{Lang: lang, URL: subURL, RawTag: rawTag})
	}

	epTitle := ""
	if tm := reAnisubEpTitleTag.FindStringSubmatch(epHTML); len(tm) > 1 {
		epTitle = decodeBasicHTML(reHTMLTags.ReplaceAllString(tm[1], ""))
	}
	return &AnisubTvEpisodeResult{
		Slug:         matched.slug,
		Category:     matched.category,
		Title:        matched.title,
		EpisodeTitle: epTitle,
		VideoURL:     videoURL,
		Kind:         kind,
		Quality:      quality,
		Qualities:    qualityVariants,
		Subtitles:    subs,
	}
}
