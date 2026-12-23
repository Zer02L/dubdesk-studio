package providers

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

var (
	NyaaBaseURLOverride = ""

	reNyaaBatchMarker   = regexp.MustCompile(`(?i)\b(?:batch|complete|season\s*\d+|s\d{1,2}|bdrip|blu-?ray)\b|\b\d{1,2}\s*[-–~]\s*\d{1,3}\b`)
	reNyaaCleanWebGroup = regexp.MustCompile(`(?i)\b(?:subsplease|erai[-\s]?raws|varyg|ember|toonshub|judas|asw|horriblesubs|ohys[-\s]?raws|leopard[-\s]?raws|nc[-\s]?raws|ai[-\s]?raws|reinforce|vcb[-\s]?studio|beatrice[-\s]?raws|moozzi2|snow[-\s]?raws|mtbb|bdrip)\b`)
	reNyaaExtraSkip     = regexp.MustCompile(`(?i)\b(?:ncop|nced|creditless|textless|preview|promo|pv\s*\d*|cm\s*\d*|menu|trailer|specials?|ova|ona)\b`)
)

// NyaaItem represents one parsed entry from Nyaa.si RSS.
type NyaaItem struct {
	Title      string
	Link       string
	InfoHash   string
	Seeders    int
	Size       string
	CategoryID string
	Trusted    bool
}

type nyaaRSSFeed struct {
	Channel struct {
		Items []struct {
			Title      string `xml:"title"`
			Link       string `xml:"link"`
			InfoHash   string `xml:"infoHash"`
			Seeders    int    `xml:"seeders"`
			Size       string `xml:"size"`
			CategoryID string `xml:"categoryId"`
			Trusted    string `xml:"trusted"`
		} `xml:"item"`
	} `xml:"channel"`
}

func nyaaBaseURL() string {
	if NyaaBaseURLOverride != "" {
		return strings.TrimRight(NyaaBaseURLOverride, "/")
	}
	return "https://nyaa.si"
}

// SearchNyaaRSS fetches and parses Nyaa.si RSS results for a category and query.
func SearchNyaaRSS(ctx context.Context, client *http.Client, category, query string) ([]NyaaItem, error) {
	u := fmt.Sprintf("%s/?page=rss&c=%s&s=seeders&o=desc&q=%s",
		nyaaBaseURL(), url.QueryEscape(category), url.QueryEscape(query))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "DubDeskStudio/2.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("nyaa rss status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var feed nyaaRSSFeed
	if err := xml.Unmarshal(raw, &feed); err != nil {
		return nil, err
	}
	out := make([]NyaaItem, 0, len(feed.Channel.Items))
	for _, it := range feed.Channel.Items {
		hash := strings.ToLower(strings.TrimSpace(it.InfoHash))
		if hash == "" {
			continue
		}
		out = append(out, NyaaItem{
			Title:      strings.TrimSpace(it.Title),
			Link:       strings.TrimSpace(it.Link),
			InfoHash:   hash,
			Seeders:    it.Seeders,
			Size:       strings.TrimSpace(it.Size),
			CategoryID: strings.TrimSpace(it.CategoryID),
			Trusted:    strings.EqualFold(strings.TrimSpace(it.Trusted), "yes"),
		})
	}
	return out, nil
}

func nyaaMatchesTitle(torrentTitle string, coreTerms []string, titleJa string) bool {
	if len(coreTerms) == 0 && strings.TrimSpace(titleJa) == "" {
		return true
	}
	normTorrent := catalog.NormalizeTitle(torrentTitle)
	for _, term := range coreTerms {
		normTerm := catalog.NormalizeTitle(term)
		if len([]rune(normTerm)) < 3 {
			continue
		}
		if strings.Contains(normTorrent, normTerm) || catalogComputeTitleSimilarity(normTorrent, normTerm) >= 0.55 {
			return true
		}
	}
	if ja := strings.TrimSpace(titleJa); len([]rune(ja)) >= 2 && strings.Contains(torrentTitle, ja) {
		return true
	}
	return false
}

// ScoreNyaaRawItem validates and scores a Nyaa RSS item for clean-video original-audio streaming.
func ScoreNyaaRawItem(item NyaaItem, coreTerms []string, titleJa string, season, episode int, isMovie, requireCleanGroup bool) (int, bool) {
	if item.Seeders <= 0 || item.InfoHash == "" || item.Title == "" {
		return 0, false
	}
	if reNSFWBlock.MatchString(item.Title) || reNonEpClip.MatchString(item.Title) {
		return 0, false
	}
	if HasForeignDubMarker(item.Title) {
		return 0, false
	}
	if !isMovie && HasWrongSeasonMarker(item.Title, season) {
		return 0, false
	}
	if !nyaaMatchesTitle(item.Title, coreTerms, titleJa) {
		return 0, false
	}
	if HasUnexpectedSequelWords(item.Title, coreTerms) {
		return 0, false
	}
	if requireCleanGroup && !reNyaaCleanWebGroup.MatchString(item.Title) {
		return 0, false
	}
	qH := ParseVideoQualityHeight(item.Title)
	if qH > 0 && qH < 460 {
		return 0, false
	}

	epScore := 0
	if !isMovie && episode > 0 {
		epScore = ScoreEpisodeFilename(item.Title, episode)
		if epScore == 0 && !reNyaaBatchMarker.MatchString(item.Title) {
			return 0, false
		}
	}

	score := epScore + min(item.Seeders, 100)
	if reCrunchyroll.MatchString(item.Title) {
		score += 45
	}
	if item.Trusted {
		score += 40
	}
	if !requireCleanGroup {
		score += 50 // prefer pure c=1_4 raw over c=1_2 softsubbed clean WEB-DL
	}
	switch {
	case qH >= 1000:
		score += 25
	case qH >= 700:
		score += 15
	case qH > 0:
		score -= 40
	}
	if strings.Contains(strings.ToLower(item.Title), ".mp4") || strings.Contains(strings.ToLower(item.Title), "mp4") {
		score += 10
	}
	return score, true
}

func extractQualityLabel(title string) string {
	if h := ParseVideoQualityHeight(title); h > 0 {
		return NormalizeHeightToQualityLabel(h)
	}
	return "HD"
}

// SearchNyaaTorrServeEpisodes searches Nyaa Raw (and clean softsub WEB-DL fallback)
// and resolves playable RAM-stream URLs via TorrServe.
func SearchNyaaTorrServeEpisodes(
	ctx context.Context,
	client *http.Client,
	torrServeURL string,
	coreTerms []string,
	titleJa string,
	season, episode int,
	isMovie bool,
) []RankedVideoCandidate {
	return SearchNyaaTorrServeEpisodesWithMAL(ctx, client, torrServeURL, coreTerms, titleJa, season, episode, isMovie, 0)
}

// SearchNyaaTorrServeEpisodesWithMAL searches SeaDex (when malID > 0), Nyaa Raw,
// clean softsub WEB-DL, and fallback indexers, resolving playable RAM-stream URLs via TorrServe.
func SearchNyaaTorrServeEpisodesWithMAL(
	ctx context.Context,
	client *http.Client,
	torrServeURL string,
	coreTerms []string,
	titleJa string,
	season, episode int,
	isMovie bool,
	malID int,
) []RankedVideoCandidate {
	if torrServeURL == "" || !CheckTorrServeAlive(ctx, client, torrServeURL) {
		return nil
	}

	var queries []string
	if len(coreTerms) > 0 {
		base := coreTerms[0]
		if !isMovie && episode > 0 {
			queries = append(queries, fmt.Sprintf("%s %02d", base, episode))
		}
		queries = append(queries, base)
	}
	if len(queries) == 0 && strings.TrimSpace(titleJa) != "" {
		queries = append(queries, titleJa)
	}
	if len(queries) == 0 && malID <= 0 {
		return nil
	}

	var (
		seaDexMu       sync.Mutex
		seaDexReleases []SeaDexRelease
		seaDexMap      = make(map[string]SeaDexRelease)
		seaDexWG       sync.WaitGroup
	)
	if malID > 0 {
		seaDexWG.Add(1)
		go func() {
			defer seaDexWG.Done()
			sdCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			rels, err := FetchSeaDexReleasesByMAL(sdCtx, client, malID)
			if err != nil || len(rels) == 0 {
				return
			}
			seaDexMu.Lock()
			seaDexReleases = rels
			for _, r := range rels {
				seaDexMap[r.InfoHash] = r
			}
			seaDexMu.Unlock()
		}()
	}

	type scoredItem struct {
		item         NyaaItem
		score        int
		isPureRaw    bool
		isSeaDex     bool
		isSeaDexBest bool
		seaDexGroup  string
	}
	seenHash := make(map[string]struct{})
	var picked []scoredItem

	runCategory := func(cat string, requireCleanGroup bool) {
		for _, q := range queries {
			items, err := SearchNyaaRSS(ctx, client, cat, q)
			if err != nil {
				continue
			}
			for _, it := range items {
				if _, exists := seenHash[it.InfoHash]; exists {
					continue
				}
				sc, ok := ScoreNyaaRawItem(it, coreTerms, titleJa, season, episode, isMovie, requireCleanGroup)
				if !ok {
					continue
				}
				seenHash[it.InfoHash] = struct{}{}
				picked = append(picked, scoredItem{
					item:      it,
					score:     sc,
					isPureRaw: !requireCleanGroup,
				})
			}
			if len(picked) >= 4 {
				break
			}
		}
	}

	// Primary: Nyaa Anime - Raw (1_4)
	runCategory("1_4", false)
	// Secondary: Nyaa Anime - English-translated (1_2) restricted to clean-video Crunchyroll/WEB-DL/BDRip groups
	runCategory("1_2", true)
	// Tertiary fallback: Knaben + TorrentsCSV + Tokyo Toshokan RSS
	if len(picked) < 2 && len(queries) > 0 {
		extraItems := make([]NyaaItem, 0, 30)
		if kItems, kerr := SearchKnabenAnimeTorrents(ctx, client, queries[0], 20); kerr == nil {
			extraItems = append(extraItems, kItems...)
		}
		if tItems, terr := SearchTorrentsCSVTorrents(ctx, client, queries[0], 20); terr == nil {
			extraItems = append(extraItems, tItems...)
		}
		if ttItems, tterr := SearchTokyoToshokanRSS(ctx, client, queries[0], false); tterr == nil {
			extraItems = append(extraItems, ttItems...)
		}
		for _, it := range extraItems {
			if _, exists := seenHash[it.InfoHash]; exists {
				continue
			}
			requireClean := !HasRawNoSubMarker(it.Title) && it.CategoryID != "1_4"
			sc, ok := ScoreNyaaRawItem(it, coreTerms, titleJa, season, episode, isMovie, requireClean)
			if !ok {
				continue
			}
			seenHash[it.InfoHash] = struct{}{}
			picked = append(picked, scoredItem{
				item:      it,
				score:     sc,
				isPureRaw: !requireClean,
			})
		}
	}

	seaDexWG.Wait()
	seaDexMu.Lock()
	for i := range picked {
		if sd, ok := seaDexMap[picked[i].item.InfoHash]; ok {
			picked[i].isSeaDex = true
			picked[i].isSeaDexBest = sd.IsBest
			picked[i].seaDexGroup = sd.ReleaseGroup
			if sd.IsBest {
				picked[i].score += 300
			} else {
				picked[i].score += 200
			}
		}
	}
	baseTitle := ""
	if len(coreTerms) > 0 {
		baseTitle = coreTerms[0]
	}
	for _, sd := range seaDexReleases {
		if _, exists := seenHash[sd.InfoHash]; exists {
			continue
		}
		seenHash[sd.InfoHash] = struct{}{}
		title := baseTitle
		if sd.ReleaseGroup != "" && title != "" {
			title = fmt.Sprintf("[%s] %s", sd.ReleaseGroup, title)
		} else if sd.ReleaseGroup != "" {
			title = sd.ReleaseGroup
		}
		sc := 250
		if sd.IsBest {
			sc = 350
		}
		picked = append(picked, scoredItem{
			item: NyaaItem{
				Title:    title,
				InfoHash: sd.InfoHash,
				Trusted:  true,
			},
			score:        sc,
			isPureRaw:    false,
			isSeaDex:     true,
			isSeaDexBest: sd.IsBest,
			seaDexGroup:  sd.ReleaseGroup,
		})
	}
	seaDexMu.Unlock()

	if len(picked) == 0 {
		return nil
	}

	sort.SliceStable(picked, func(i, j int) bool {
		return picked[i].score > picked[j].score
	})
	if len(picked) > 3 {
		picked = picked[:3]
	}

	results := make([]*RankedVideoCandidate, len(picked))
	var regWG sync.WaitGroup
	for idx, p := range picked {
		i := idx
		cand := p
		regWG.Add(1)
		go func() {
			defer regWG.Done()
			regCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
			defer cancel()
			magnet := buildMagnetURL(cand.item.InfoHash, cand.item.Title)
			files, err := RegisterTorrServeTorrent(regCtx, client, torrServeURL, magnet)
			if err != nil {
				return
			}
			file := PickTorrServeEpisodeFile(files, episode, isMovie)
			fileID := 1
			fileName := cand.item.Title + ".mkv"
			if file != nil {
				fileID = file.ID
				fileName = path.Base(file.Path)
			}
			streamKind, ok := videoStreamTypeForPath(fileName)
			if !ok {
				streamKind = "mkv"
			}
			quality := extractQualityLabel(fileName + " " + cand.item.Title)
			codecLabel := "MKV→HLS"
			if streamKind == "mp4" {
				codecLabel = "MP4"
			}
			rawTag := "Без субтитров (Nyaa Raw)"
			sourceSite := "nyaa.si"
			sourceLabel := fmt.Sprintf("nyaa.si (TorrServe · %d сид.)", cand.item.Seeders)
			rank := 5 + i
			if !cand.isPureRaw {
				rawTag = "Чистое видео (Nyaa WEB-DL)"
			}
			if cand.isSeaDex {
				rank = 2 + i
				sourceSite = "seadex.moe"
				grp := cand.seaDexGroup
				if grp == "" {
					grp = "SeaDex"
				}
				if cand.isSeaDexBest {
					rawTag = "SeaDex Best (Без хардсаба)"
					sourceLabel = fmt.Sprintf("seadex.moe (%s · Best)", grp)
				} else {
					rawTag = "SeaDex (Без хардсаба)"
					sourceLabel = fmt.Sprintf("seadex.moe (%s · TorrServe)", grp)
				}
			}
			streamURL := fmt.Sprintf("/api/proxy/torrserve?hash=%s&index=%d&name=%s",
				cand.item.InfoHash, fileID, url.QueryEscape(fileName))

			results[i] = &RankedVideoCandidate{
				Rank: rank,
				Source: catalog.OnlineVideoSource{
					ID:              fmt.Sprintf("nyaa-torrserve-%s-%d", cand.item.InfoHash[:min(12, len(cand.item.InfoHash))], fileID),
					Title:           fmt.Sprintf("%s · Оригинал JP (%s %s) · %s", rawTag, quality, codecLabel, cand.item.Title),
					Provider:        "nyaa_torrserve",
					SourceSite:      sourceSite,
					SourceLabel:     sourceLabel,
					StreamURL:       streamURL,
					StreamType:      streamKind,
					Quality:         quality,
					AudioType:       "original",
					AudioLabel:      "Оригинал JP",
					Language:        "jp",
					SubtitleMode:    "none",
					Codec:           codecLabel,
					ExactMatch:      true,
					IsOriginalAudio: true,
					HasSubtitles:    false,
					ProxyRequired:   false,
				},
			}
		}()
	}
	regWG.Wait()

	out := make([]RankedVideoCandidate, 0, len(picked))
	for _, r := range results {
		if r != nil {
			out = append(out, *r)
		}
	}
	return out
}
