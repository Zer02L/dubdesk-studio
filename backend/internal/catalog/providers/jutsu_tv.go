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

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

const (
	jutsuTVHost   = "jutsu.tv"
	jutsuTVOrigin = "https://jutsu.tv"
	kodikOrigin   = "https://kodikplayer.com"
)

type JutsuTVSearchCard struct {
	ID    string
	Path  string
	Title string
}

type KodikSerialTranslation struct {
	MediaID   string
	MediaHash string
	MediaType string
	Label     string
}

type KodikSerialEpisode struct {
	Number string
	ID     string
	Hash   string
}

type JutsuKodikEpisodeResult struct {
	ID           string
	URL          string
	Quality      string
	Qualities    []catalog.VideoQualityVariant
	Label        string
	Original     bool
	SubtitleMode string
	TierRank     int
}

var (
	reJutsuAnchor       = regexp.MustCompile(`(?is)<a\b([^>]*)>(.*?)</a>`)
	reJutsuHref         = regexp.MustCompile(`(?i)\bhref="(/(\d+)-[^"]+\.html)"`)
	reJutsuPlayerID     = regexp.MustCompile(`data-player-anime-id="(\d+)"`)
	reJutsuOriginalName = regexp.MustCompile(`(?is)class="[^"]*jutsutv-zfx__original[^"]*"[^>]*>([^<]+)</div>`)
	reKodikOption       = regexp.MustCompile(`(?is)<option\b([^>]*)>(.*?)</option>`)
	reKodikValue        = regexp.MustCompile(`(?i)\bvalue="([^"]*)"`)
	reKodikDataID       = regexp.MustCompile(`(?i)\bdata-id="([^"]*)"`)
	reKodikDataHash     = regexp.MustCompile(`(?i)\bdata-hash="([^"]*)"`)
	reKodikMediaID      = regexp.MustCompile(`(?i)\bdata-media-id="([^"]*)"`)
	reKodikMediaHash    = regexp.MustCompile(`(?i)\bdata-media-hash="([^"]*)"`)
	reKodikMediaType    = regexp.MustCompile(`(?i)\bdata-media-type="([^"]*)"`)
	reKodikTitle        = regexp.MustCompile(`(?i)\bdata-title="([^"]*)"`)
	reKodikSerialPath   = regexp.MustCompile(`^/serial/\d+/[a-z0-9]+`)
	reKodikVideoPath    = regexp.MustCompile(`^/video/`)
	reJutsuSeasonNumber = regexp.MustCompile(`(?i)(\d+)\s*(?:сезон|season)`)
)

// ParseJutsuTVSearchHTML extracts anime cards from a jutsu.tv search results page.
func ParseJutsuTVSearchHTML(rawHTML string) []JutsuTVSearchCard {
	var out []JutsuTVSearchCard
	seen := make(map[string]struct{})
	for _, m := range reJutsuAnchor.FindAllStringSubmatch(rawHTML, -1) {
		attrs, body := m[1], m[2]
		if !strings.Contains(attrs, "krasik__title") {
			continue
		}
		hm := reJutsuHref.FindStringSubmatch(attrs)
		if len(hm) < 3 {
			continue
		}
		if _, dup := seen[hm[2]]; dup {
			continue
		}
		title := decodeBasicHTML(reHTMLTags.ReplaceAllString(body, ""))
		title = strings.TrimSpace(normalizeCyrillicHomoglyphs(title))
		if title == "" {
			continue
		}
		seen[hm[2]] = struct{}{}
		out = append(out, JutsuTVSearchCard{ID: hm[2], Path: hm[1], Title: title})
	}
	return out
}

// ParseJutsuTVAnimePage extracts the player anime id and original (romaji) title from an anime page.
func ParseJutsuTVAnimePage(rawHTML string) (playerID, originalTitle string) {
	if m := reJutsuPlayerID.FindStringSubmatch(rawHTML); len(m) > 1 {
		playerID = m[1]
	}
	if m := reJutsuOriginalName.FindStringSubmatch(rawHTML); len(m) > 1 {
		originalTitle = strings.TrimSpace(decodeBasicHTML(m[1]))
	}
	return playerID, originalTitle
}

// ParseKodikSerialTranslations extracts translation options from a Kodik serial embed page.
func ParseKodikSerialTranslations(rawHTML string) []KodikSerialTranslation {
	var out []KodikSerialTranslation
	seen := make(map[string]struct{})
	for _, m := range reKodikOption.FindAllStringSubmatch(rawHTML, -1) {
		attrs := m[1]
		mid := reKodikMediaID.FindStringSubmatch(attrs)
		mh := reKodikMediaHash.FindStringSubmatch(attrs)
		if len(mid) < 2 || len(mh) < 2 {
			continue
		}
		title := ""
		if tm := reKodikTitle.FindStringSubmatch(attrs); len(tm) > 1 {
			title = strings.TrimSpace(decodeBasicHTML(tm[1]))
		}
		if title == "" {
			continue
		}
		key := mid[1] + ":" + mh[1]
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		mediaType := ""
		if mm := reKodikMediaType.FindStringSubmatch(attrs); len(mm) > 1 {
			mediaType = mm[1]
		}
		out = append(out, KodikSerialTranslation{
			MediaID: mid[1], MediaHash: mh[1], MediaType: mediaType, Label: title,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return RankKodikTranslation(out[i].Label) < RankKodikTranslation(out[j].Label)
	})
	return out
}

// ParseKodikSerialEpisodes extracts episode id/hash pairs from a Kodik serial embed page.
func ParseKodikSerialEpisodes(rawHTML string) []KodikSerialEpisode {
	var out []KodikSerialEpisode
	seen := make(map[string]struct{})
	for _, m := range reKodikOption.FindAllStringSubmatch(rawHTML, -1) {
		attrs := m[1]
		idm := reKodikDataID.FindStringSubmatch(attrs)
		hm := reKodikDataHash.FindStringSubmatch(attrs)
		vm := reKodikValue.FindStringSubmatch(attrs)
		if len(idm) < 2 || len(hm) < 2 || len(vm) < 2 {
			continue
		}
		if _, err := strconv.Atoi(vm[1]); err != nil {
			continue
		}
		if _, dup := seen[vm[1]]; dup {
			continue
		}
		seen[vm[1]] = struct{}{}
		out = append(out, KodikSerialEpisode{Number: vm[1], ID: idm[1], Hash: hm[1]})
	}
	return out
}

func kodikTranslationURL(tr KodikSerialTranslation) string {
	return fmt.Sprintf("%s/serial/%s/%s/720p", kodikOrigin, tr.MediaID, tr.MediaHash)
}

func kodikEpisodeURL(ep KodikSerialEpisode) string {
	return fmt.Sprintf("%s/seria/%s/%s/720p", kodikOrigin, ep.ID, ep.Hash)
}

func jutsuTranslationRank(label string, idx int) (original bool, subtitleMode string, rank int) {
	lower := strings.ToLower(label)
	if HasForeignDubMarker(lower) && !reKodikSubTag.MatchString(lower) {
		return false, "none", -1
	}
	subbed := reKodikSubTag.MatchString(lower)
	if IsCleanOriginalKodikLabel(lower) || IsAllowedKodikTranslation(lower) {
		if subbed {
			return true, "ru", 12 + idx
		}
		return true, "none", 10 + idx
	}
	return false, "none", -1
}

// SearchJutsuTVEpisodes resolves jutsu.tv's Kodik embeds into direct HLS streams.
func SearchJutsuTVEpisodes(ctx context.Context, client *http.Client, titleEn, titleRomaji, titleRu string, season, episode int, isAnime, isMovie bool) []JutsuKodikEpisodeResult {
	if !isAnime {
		return nil
	}
	var queries []string
	seenQ := make(map[string]struct{})
	for _, s := range []string{titleRu, titleEn, titleRomaji} {
		cleaned := strings.Join(strings.Fields(rePunctClean.ReplaceAllString(strings.TrimSpace(s), " ")), " ")
		if len([]rune(cleaned)) < 3 {
			continue
		}
		key := strings.ToLower(cleaned)
		if _, dup := seenQ[key]; dup {
			continue
		}
		seenQ[key] = struct{}{}
		queries = append(queries, cleaned)
	}
	if len(queries) == 0 {
		return nil
	}
	var compareTerms []string
	for _, s := range []string{titleRu, titleEn, titleRomaji} {
		if len([]rune(strings.TrimSpace(s))) >= 3 {
			compareTerms = append(compareTerms, s)
		}
	}

	var best JutsuTVSearchCard
	bestScore := 0.0
	for _, q := range queries {
		body, err := doGetText(ctx, client, jutsuTVOrigin+"/search?q="+url.QueryEscape(q), map[string]string{
			"Referer": jutsuTVOrigin + "/",
		})
		if err != nil || body == "" {
			continue
		}
		for _, card := range ParseJutsuTVSearchHTML(body) {
			if HasWrongSeasonMarker(card.Title, season) || HasUnexpectedSequelWords(card.Title, compareTerms) {
				continue
			}
			score := 0.0
			for _, term := range compareTerms {
				score = max(score, catalog.ComputeTitleSimilarity(term, card.Title))
			}
			if m := reJutsuSeasonNumber.FindStringSubmatch(card.Title); len(m) > 1 {
				n, _ := strconv.Atoi(m[1])
				if season > 0 && n > 0 && n != season {
					continue
				}
			}
			if score > bestScore {
				bestScore = score
				best = card
			}
		}
		if bestScore >= 0.85 {
			break
		}
	}
	if bestScore < 0.32 || best.Path == "" {
		return nil
	}

	pageURL := jutsuTVOrigin + best.Path
	pageHTML, err := doGetText(ctx, client, pageURL, map[string]string{"Referer": jutsuTVOrigin + "/"})
	if err != nil || pageHTML == "" {
		return nil
	}
	playerID, originalTitle := ParseJutsuTVAnimePage(pageHTML)
	if playerID == "" {
		return nil
	}
	if originalTitle != "" {
		for _, term := range compareTerms {
			bestScore = max(bestScore, catalog.ComputeTitleSimilarity(term, originalTitle))
		}
	}

	var playerResp struct {
		Status bool `json:"status"`
		Data   struct {
			Kind string `json:"kind"`
			Src  string `json:"src"`
		} `json:"data"`
	}
	playerURL := fmt.Sprintf("%s/engine/ajax/controller.php?mod=player&id=%s&slot=1", jutsuTVOrigin, url.QueryEscape(playerID))
	if err := doGetJSON(ctx, client, playerURL, map[string]string{"Referer": pageURL}, &playerResp); err != nil || !playerResp.Status {
		return nil
	}
	embedURL := IsAllowedKodikIframe(playerResp.Data.Src)
	if embedURL == "" {
		return nil
	}

	parsedEmbed, err := url.Parse(embedURL)
	if err != nil {
		return nil
	}
	embedPath := parsedEmbed.EscapedPath()

	// Single-video embeds without a translation selector are RU dubs, so skip them.
	if reKodikVideoPath.MatchString(embedPath) {
		return nil
	}
	if !reKodikSerialPath.MatchString(embedPath) {
		return nil
	}

	embedHTML, err := doGetText(ctx, client, embedURL, map[string]string{"Referer": jutsuTVOrigin + "/"})
	if err != nil || embedHTML == "" {
		return nil
	}
	translations := ParseKodikSerialTranslations(embedHTML)
	if len(translations) == 0 {
		return nil
	}
	if len(translations) > 2 {
		translations = translations[:2]
	}

	wantEpisode := episode
	if isMovie {
		wantEpisode = 1
	}
	episodeStr := strconv.Itoa(wantEpisode)

	var out []JutsuKodikEpisodeResult
	for idx, tr := range translations {
		original, subtitleMode, rank := jutsuTranslationRank(tr.Label, idx)
		if rank < 0 {
			continue
		}
		trURL := kodikTranslationURL(tr)
		trHTML := embedHTML
		if trURL != embedURL {
			trHTML, err = doGetText(ctx, client, trURL, map[string]string{"Referer": jutsuTVOrigin + "/"})
			if err != nil || trHTML == "" {
				continue
			}
		}
		var matched *KodikSerialEpisode
		for _, ep := range ParseKodikSerialEpisodes(trHTML) {
			if ep.Number == episodeStr {
				matched = &ep
				break
			}
		}
		if matched == nil {
			continue
		}
		hls := ResolveKodikDirectHLS(ctx, client, kodikEpisodeURL(*matched), trURL)
		if hls == nil {
			continue
		}
		out = append(out, JutsuKodikEpisodeResult{
			ID:           fmt.Sprintf("jutsu-tv-%s-e%d-%d", best.ID, wantEpisode, idx),
			URL:          hls.URL,
			Quality:      hls.Quality,
			Qualities:    hls.Qualities,
			Label:        tr.Label,
			Original:     original,
			SubtitleMode: subtitleMode,
			TierRank:     rank,
		})
	}
	return out
}
