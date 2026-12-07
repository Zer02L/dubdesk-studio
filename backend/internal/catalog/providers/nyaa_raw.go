package providers

import (
	"bytes"
	"context"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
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

const DefaultTorrServeURL = "http://127.0.0.1:8090"

var (
	NyaaBaseURLOverride          = ""
	KnabenBaseURLOverride        = ""
	TorrentsCSVBaseURLOverride   = ""
	TokyoToshokanBaseURLOverride = ""

	reTokyoMagnetBTIH = regexp.MustCompile(`(?i)magnet:\?[^"'\s]*xt=urn:btih:([a-f0-9]{40}|[a-z2-7]{32})`)
	reTokyoSize       = regexp.MustCompile(`(?i)Size:\s*([^<\r\n]+)`)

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

// TorrServeFileStat describes a file entry returned by TorrServe /torrents.
type TorrServeFileStat struct {
	ID     int    `json:"id"`
	Path   string `json:"path"`
	Length int64  `json:"length"`
}

// NyaaTorrentSearchItem represents an interactive Nyaa.si torrent search result.
type NyaaTorrentSearchItem struct {
	Title         string `json:"title"`
	InfoHash      string `json:"info_hash"`
	Magnet        string `json:"magnet"`
	NyaaURL       string `json:"nyaa_url,omitempty"`
	Seeders       int    `json:"seeders"`
	Size          string `json:"size"`
	Category      string `json:"category"` // "raw" | "clean_web" | "other"
	Quality       string `json:"quality"`
	IsCleanRaw    bool   `json:"is_clean_raw"`
	Trusted       bool   `json:"trusted"`
	SourceTracker string `json:"source_tracker,omitempty"`
}

// TorrServeVideoFile describes a playable video file inside a torrent registered in TorrServe.
type TorrServeVideoFile struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	SizeBytes  int64  `json:"size_bytes"`
	StreamURL  string `json:"stream_url"`
	StreamType string `json:"stream_type"` // "mp4" | "mkv"
	Quality    string `json:"quality"`
}

// ResolveTorrServeURL normalizes the configured TorrServe base URL.
// Returns "" if explicitly disabled ("off", "none", "disabled", "false", "0").
func ResolveTorrServeURL(explicit string) string {
	s := strings.TrimSpace(explicit)
	switch strings.ToLower(s) {
	case "off", "none", "disabled", "false", "0":
		return ""
	case "":
		return DefaultTorrServeURL
	default:
		return strings.TrimRight(s, "/")
	}
}

// CheckTorrServeAlive performs a fast /echo check against TorrServe.
func CheckTorrServeAlive(ctx context.Context, client *http.Client, torrServeURL string) bool {
	if torrServeURL == "" {
		return false
	}
	probeCtx, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, strings.TrimRight(torrServeURL, "/")+"/echo", nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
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

func buildMagnetURL(infoHash, title string) string {
	var b strings.Builder
	b.WriteString("magnet:?xt=urn:btih:")
	b.WriteString(strings.ToLower(strings.TrimSpace(infoHash)))
	if strings.TrimSpace(title) != "" {
		b.WriteString("&dn=")
		b.WriteString(url.QueryEscape(strings.TrimSpace(title)))
	}
	for _, tr := range []string{
		"http://nyaa.tracker.wf:7777/announce",
		"udp://tracker.opentrackr.org:1337/announce",
		"udp://open.stealth.si:80/announce",
		"udp://tracker.torrent.eu.org:451/announce",
	} {
		b.WriteString("&tr=")
		b.WriteString(url.QueryEscape(tr))
	}
	return b.String()
}

func extractHashFromMagnet(magnet string) string {
	if u, err := url.Parse(strings.TrimSpace(magnet)); err == nil {
		xt := u.Query().Get("xt")
		if strings.HasPrefix(strings.ToLower(xt), "urn:btih:") {
			return strings.ToLower(strings.TrimSpace(xt[len("urn:btih:"):]))
		}
	}
	return ""
}

func torrServeDoAction(ctx context.Context, client *http.Client, torrServeURL string, body map[string]any) (string, []TorrServeFileStat, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return "", nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(torrServeURL, "/")+"/torrents", bytes.NewReader(payload))
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", nil, fmt.Errorf("torrserve status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", nil, err
	}
	var parsed struct {
		Hash      string              `json:"hash"`
		FileStats []TorrServeFileStat `json:"file_stats"`
		Data      *struct {
			TorrServe struct {
				FileStats []TorrServeFileStat `json:"file_stats"`
			} `json:"TorrServe"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", nil, err
	}
	if len(parsed.FileStats) > 0 {
		return parsed.Hash, parsed.FileStats, nil
	}
	if parsed.Data != nil && len(parsed.Data.TorrServe.FileStats) > 0 {
		return parsed.Hash, parsed.Data.TorrServe.FileStats, nil
	}
	return parsed.Hash, nil, nil
}

// RegisterTorrServeTorrent adds a magnet link ephemerally (save_to_db: false) and polls briefly until file_stats are ready.
func RegisterTorrServeTorrent(ctx context.Context, client *http.Client, torrServeURL, magnet string) ([]TorrServeFileStat, error) {
	hash, files, err := torrServeDoAction(ctx, client, torrServeURL, map[string]any{
		"action":     "add",
		"link":       magnet,
		"save_to_db": false,
	})
	if err != nil || len(files) > 0 {
		return files, err
	}
	if hash == "" {
		hash = extractHashFromMagnet(magnet)
	}
	if hash == "" {
		return nil, nil
	}

	// TorrServer fetches torrent metadata asynchronously from DHT/trackers; poll briefly for file_stats.
	for attempt := 0; attempt < 10; attempt++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(600 * time.Millisecond):
		}
		_, polledFiles, perr := torrServeDoAction(ctx, client, torrServeURL, map[string]any{
			"action": "get",
			"hash":   hash,
		})
		if perr == nil && len(polledFiles) > 0 {
			return polledFiles, nil
		}
	}
	return nil, nil
}

func videoStreamTypeForPath(p string) (string, bool) {
	ext := strings.ToLower(path.Ext(strings.TrimSpace(p)))
	switch ext {
	case ".mp4", ".m4v", ".webm":
		return "mp4", true
	case ".mkv", ".ts", ".avi", ".mov":
		return "mkv", true
	default:
		return "", false
	}
}

// PickTorrServeEpisodeFile selects the matching episode video file from TorrServe file_stats.
func PickTorrServeEpisodeFile(files []TorrServeFileStat, episode int, isMovie bool) *TorrServeFileStat {
	type scoredFile struct {
		file  TorrServeFileStat
		score int
	}
	var candidates []scoredFile
	var allVideos []TorrServeFileStat
	for _, f := range files {
		kind, ok := videoStreamTypeForPath(f.Path)
		if !ok {
			continue
		}
		if f.Length > 0 && f.Length < 10*1024*1024 {
			continue
		}
		base := path.Base(f.Path)
		if !isMovie && reNyaaExtraSkip.MatchString(base) {
			continue
		}
		qH := ParseVideoQualityHeight(base)
		if qH > 0 && qH < 460 {
			continue
		}
		allVideos = append(allVideos, f)
		sc := 0
		if !isMovie && episode > 0 {
			sc = ScoreEpisodeFilename(base, episode)
			if sc == 0 {
				continue
			}
		} else {
			sc = 50
		}
		if kind == "mp4" {
			sc += 15
		}
		switch {
		case qH >= 1000:
			sc += 15
		case qH >= 700:
			sc += 10
		case qH > 0:
			sc -= 20
		}
		candidates = append(candidates, scoredFile{file: f, score: sc})
	}
	if len(candidates) == 0 && len(allVideos) == 1 {
		f := allVideos[0]
		return &f
	}
	if len(candidates) == 0 {
		return nil
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].file.Length > candidates[j].file.Length
	})
	f := candidates[0].file
	return &f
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

func tokyoToshokanBaseURL() string {
	if TokyoToshokanBaseURLOverride != "" {
		return strings.TrimRight(TokyoToshokanBaseURLOverride, "/")
	}
	return "https://www.tokyotosho.info"
}

func normalizeBTIHToHex(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) == 40 {
		return strings.ToLower(raw)
	}
	if len(raw) == 32 {
		decoded, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(raw))
		if err == nil && len(decoded) == 20 {
			return hex.EncodeToString(decoded)
		}
	}
	return ""
}

// SearchTokyoToshokanRSS searches Tokyo Toshokan RSS for Anime and Raws torrents.
func SearchTokyoToshokanRSS(ctx context.Context, client *http.Client, query string, rawsOnly bool) ([]NyaaItem, error) {
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	u := fmt.Sprintf("%s/rss.php?terms=%s", tokyoToshokanBaseURL(), url.QueryEscape(strings.TrimSpace(query)))
	if rawsOnly {
		u += "&type=7"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultUserAgent)

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("tokyotosho status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var feed struct {
		Channel struct {
			Items []struct {
				Category    string `xml:"category"`
				Title       string `xml:"title"`
				Link        string `xml:"link"`
				Description string `xml:"description"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, err
	}
	out := make([]NyaaItem, 0, len(feed.Channel.Items))
	for _, it := range feed.Channel.Items {
		title := strings.TrimSpace(it.Title)
		if title == "" {
			continue
		}
		catLower := strings.ToLower(strings.TrimSpace(it.Category))
		catID := "1_2"
		if strings.Contains(catLower, "raw") {
			catID = "1_4"
		} else if catLower != "" && !strings.Contains(catLower, "anime") {
			continue
		}
		if rawsOnly && catID != "1_4" {
			continue
		}
		m := reTokyoMagnetBTIH.FindStringSubmatch(it.Description)
		if len(m) < 2 {
			continue
		}
		hash := normalizeBTIHToHex(m[1])
		if hash == "" {
			continue
		}
		sizeStr := ""
		if sm := reTokyoSize.FindStringSubmatch(it.Description); len(sm) > 1 {
			sizeStr = strings.TrimSpace(sm[1])
		}
		out = append(out, NyaaItem{
			Title:      title,
			Link:       strings.TrimSpace(it.Link),
			InfoHash:   hash,
			Seeders:    1,
			Size:       sizeStr,
			CategoryID: catID,
			Trusted:    reNyaaCleanWebGroup.MatchString(title) || catID == "1_4",
		})
	}
	return out, nil
}

func knabenBaseURL() string {
	if KnabenBaseURLOverride != "" {
		return strings.TrimRight(KnabenBaseURLOverride, "/")
	}
	return "https://api.knaben.org"
}

func torrentsCSVBaseURL() string {
	if TorrentsCSVBaseURLOverride != "" {
		return strings.TrimRight(TorrentsCSVBaseURLOverride, "/")
	}
	return "https://torrents-csv.com"
}

func formatBytesSize(bytes int64) string {
	if bytes <= 0 {
		return ""
	}
	const giB = 1024 * 1024 * 1024
	const miB = 1024 * 1024
	if bytes >= giB {
		return fmt.Sprintf("%.2f GiB", float64(bytes)/float64(giB))
	}
	return fmt.Sprintf("%d MiB", max(1, bytes/miB))
}

// SearchKnabenAnimeTorrents queries Knaben API (Nyaa/RuTracker/etc. anime index) over HTTPS JSON.
func SearchKnabenAnimeTorrents(ctx context.Context, client *http.Client, query string, limit int) ([]NyaaItem, error) {
	if limit <= 0 {
		limit = 25
	}
	payload, err := json.Marshal(map[string]any{
		"search_field":    "title",
		"query":           query,
		"categories":      []int{6000000},
		"order_by":        "seeders",
		"order_direction": "desc",
		"size":            limit,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, knabenBaseURL()+"/v1", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "DubDeskStudio/2.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("knaben status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Hits []struct {
			Title        string  `json:"title"`
			Hash         string  `json:"hash"`
			Bytes        int64   `json:"bytes"`
			Seeders      int     `json:"seeders"`
			LiveSeeders  int     `json:"liveSeeders"`
			CachedOrigin string  `json:"cachedOrigin"`
			Category     string  `json:"category"`
			Details      string  `json:"details"`
			VirusScore   float64 `json:"virusDetection"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]NyaaItem, 0, len(parsed.Hits))
	for _, h := range parsed.Hits {
		hash := strings.ToLower(strings.TrimSpace(h.Hash))
		if hash == "" || h.VirusScore >= 0.8 {
			continue
		}
		seeders := max(h.Seeders, h.LiveSeeders)
		catID := "1_2"
		if strings.Contains(strings.ToLower(h.Category), "raw") || HasRawNoSubMarker(h.Title) {
			catID = "1_4"
		}
		origin := strings.TrimSpace(h.CachedOrigin)
		if origin == "" {
			origin = "Knaben"
		}
		out = append(out, NyaaItem{
			Title:      strings.TrimSpace(h.Title),
			Link:       strings.TrimSpace(h.Details),
			InfoHash:   hash,
			Seeders:    seeders,
			Size:       formatBytesSize(h.Bytes),
			CategoryID: catID,
			Trusted:    reNyaaCleanWebGroup.MatchString(h.Title),
		})
		_ = origin
	}
	return out, nil
}

// SearchTorrentsCSVTorrents queries TorrentsCSV open-source JSON index, filtering strictly to trusted anime raw/WEB-DL groups.
func SearchTorrentsCSVTorrents(ctx context.Context, client *http.Client, query string, limit int) ([]NyaaItem, error) {
	if limit <= 0 {
		limit = 25
	}
	u := fmt.Sprintf("%s/service/search?q=%s&size=%d",
		torrentsCSVBaseURL(), url.QueryEscape(query), limit)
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
		return nil, fmt.Errorf("torrents-csv status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Torrents []struct {
			InfoHash  string `json:"infohash"`
			Name      string `json:"name"`
			SizeBytes int64  `json:"size_bytes"`
			Seeders   int    `json:"seeders"`
		} `json:"torrents"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]NyaaItem, 0, len(parsed.Torrents))
	for _, t := range parsed.Torrents {
		hash := strings.ToLower(strings.TrimSpace(t.InfoHash))
		name := strings.TrimSpace(t.Name)
		if hash == "" || name == "" {
			continue
		}
		if !reNyaaCleanWebGroup.MatchString(name) && !HasRawNoSubMarker(name) {
			continue
		}
		catID := "1_2"
		if HasRawNoSubMarker(name) {
			catID = "1_4"
		}
		out = append(out, NyaaItem{
			Title:      name,
			InfoHash:   hash,
			Seeders:    t.Seeders,
			Size:       formatBytesSize(t.SizeBytes),
			CategoryID: catID,
			Trusted:    reNyaaCleanWebGroup.MatchString(name),
		})
	}
	return out, nil
}

// SearchNyaaTorrentsInteractive searches Nyaa.si RSS, Knaben, and TorrentsCSV concurrently for the UI torrent browser.
// filterMode: "raw" (c=1_4), "clean_web" (c=1_4 + clean c=1_2 groups), or "all" (c=1_0).
func SearchNyaaTorrentsInteractive(ctx context.Context, client *http.Client, query, filterMode string, trustedOnly bool) ([]NyaaTorrentSearchItem, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []NyaaTorrentSearchItem{}, nil
	}

	type catSpec struct {
		cat          string
		requireClean bool
		label        string
	}
	categories := []catSpec{
		{"1_4", false, "raw"},
	}
	mode := strings.ToLower(strings.TrimSpace(filterMode))
	switch mode {
	case "clean_web":
		categories = append(categories, catSpec{"1_2", true, "clean_web"})
	case "all":
		categories = []catSpec{
			{"1_4", false, "raw"},
			{"1_0", false, "other"},
		}
	}

	type sourcedItem struct {
		item         NyaaItem
		catLabel     string
		requireClean bool
		tracker      string
	}
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		rawList  []sourcedItem
		firstErr error
	)

	// 1. Nyaa.si RSS categories
	for _, c := range categories {
		cs := c
		wg.Add(1)
		go func() {
			defer wg.Done()
			items, err := SearchNyaaRSS(ctx, client, cs.cat, q)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				return
			}
			for _, it := range items {
				rawList = append(rawList, sourcedItem{
					item:         it,
					catLabel:     cs.label,
					requireClean: cs.requireClean,
					tracker:      "nyaa.si",
				})
			}
		}()
	}

	// 2. Knaben Anime index (Nyaa/RuTracker mirror)
	wg.Add(1)
	go func() {
		defer wg.Done()
		items, err := SearchKnabenAnimeTorrents(ctx, client, q, 25)
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, it := range items {
			lbl := "clean_web"
			reqClean := true
			if it.CategoryID == "1_4" {
				lbl = "raw"
				reqClean = false
			}
			if mode == "raw" && it.CategoryID != "1_4" {
				continue
			}
			if mode == "all" {
				reqClean = false
			}
			rawList = append(rawList, sourcedItem{
				item:         it,
				catLabel:     lbl,
				requireClean: reqClean,
				tracker:      "knaben",
			})
		}
	}()

	// 3. TorrentsCSV (strictly trusted clean-video groups)
	wg.Add(1)
	go func() {
		defer wg.Done()
		items, err := SearchTorrentsCSVTorrents(ctx, client, q, 25)
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, it := range items {
			lbl := "clean_web"
			if it.CategoryID == "1_4" {
				lbl = "raw"
			}
			if mode == "raw" && it.CategoryID != "1_4" {
				continue
			}
			rawList = append(rawList, sourcedItem{
				item:         it,
				catLabel:     lbl,
				requireClean: mode != "all",
				tracker:      "torrents-csv",
			})
		}
	}()

	// 4. Tokyo Toshokan RSS
	wg.Add(1)
	go func() {
		defer wg.Done()
		items, err := SearchTokyoToshokanRSS(ctx, client, q, mode == "raw")
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, it := range items {
			lbl := "clean_web"
			reqClean := true
			if it.CategoryID == "1_4" {
				lbl = "raw"
				reqClean = false
			}
			if mode == "all" {
				reqClean = false
			}
			rawList = append(rawList, sourcedItem{
				item:         it,
				catLabel:     lbl,
				requireClean: reqClean,
				tracker:      "tokyotosho",
			})
		}
	}()

	wg.Wait()

	seen := make(map[string]int) // infoHash -> index in out
	out := make([]NyaaTorrentSearchItem, 0, 40)
	for _, entry := range rawList {
		it := entry.item
		if it.InfoHash == "" || it.Seeders <= 0 || reNSFWBlock.MatchString(it.Title) {
			continue
		}
		if qH := ParseVideoQualityHeight(it.Title); qH > 0 && qH < 460 {
			continue
		}
		if trustedOnly && !it.Trusted {
			continue
		}
		isForeignDub := HasForeignDubMarker(it.Title)
		if entry.catLabel != "other" && isForeignDub {
			continue
		}
		if entry.requireClean && !reNyaaCleanWebGroup.MatchString(it.Title) {
			continue
		}

		if existingIdx, exists := seen[it.InfoHash]; exists {
			if it.Trusted && !out[existingIdx].Trusted {
				out[existingIdx].Trusted = true
			}
			if it.Seeders > out[existingIdx].Seeders {
				out[existingIdx].Seeders = it.Seeders
			}
			continue
		}

		catLabel := entry.catLabel
		isClean := !isForeignDub && (entry.catLabel == "raw" || entry.catLabel == "clean_web" || reNyaaCleanWebGroup.MatchString(it.Title))
		if catLabel == "other" && !isForeignDub && it.CategoryID == "1_4" {
			catLabel = "raw"
			isClean = true
		} else if catLabel == "other" && !isForeignDub && reNyaaCleanWebGroup.MatchString(it.Title) {
			catLabel = "clean_web"
			isClean = true
		}

		magnet := buildMagnetURL(it.InfoHash, it.Title)
		nyaaURL := ""
		if strings.HasPrefix(it.Link, "https://") {
			nyaaURL = strings.Replace(it.Link, "/download/", "/view/", 1)
			nyaaURL = strings.TrimSuffix(nyaaURL, ".torrent")
		}

		seen[it.InfoHash] = len(out)
		out = append(out, NyaaTorrentSearchItem{
			Title:         it.Title,
			InfoHash:      it.InfoHash,
			Magnet:        magnet,
			NyaaURL:       nyaaURL,
			Seeders:       it.Seeders,
			Size:          it.Size,
			Category:      catLabel,
			Quality:       extractQualityLabel(it.Title),
			IsCleanRaw:    isClean,
			Trusted:       it.Trusted,
			SourceTracker: entry.tracker,
		})
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	has720Plus := false
	for _, it := range out {
		if ParseVideoQualityHeight(it.Quality) >= 700 {
			has720Plus = true
			break
		}
	}
	if has720Plus {
		filtered := make([]NyaaTorrentSearchItem, 0, len(out))
		for _, it := range out {
			if h := ParseVideoQualityHeight(it.Quality); h > 0 && h < 700 {
				continue
			}
			filtered = append(filtered, it)
		}
		out = filtered
	}
	sort.SliceStable(out, func(i, j int) bool {
		hi := ParseVideoQualityHeight(out[i].Quality)
		hj := ParseVideoQualityHeight(out[j].Quality)
		sub720i := hi > 0 && hi < 700
		sub720j := hj > 0 && hj < 700
		if sub720i != sub720j {
			return !sub720i
		}
		ci := reCrunchyroll.MatchString(out[i].Title)
		cj := reCrunchyroll.MatchString(out[j].Title)
		if ci != cj {
			return ci
		}
		if out[i].Trusted != out[j].Trusted {
			return out[i].Trusted
		}
		if out[i].IsCleanRaw != out[j].IsCleanRaw {
			return out[i].IsCleanRaw
		}
		return out[i].Seeders > out[j].Seeders
	})
	if len(out) > 50 {
		out = out[:50]
	}
	return out, nil
}

// ListTorrServeVideoFiles registers a magnet/infohash in TorrServe (ephemerally) and lists playable video files.
func ListTorrServeVideoFiles(ctx context.Context, client *http.Client, torrServeURL, magnetOrHash string) ([]TorrServeVideoFile, string, error) {
	if torrServeURL == "" {
		return nil, "", fmt.Errorf("torrserve is not configured")
	}
	raw := strings.TrimSpace(magnetOrHash)
	if raw == "" {
		return nil, "", fmt.Errorf("magnet or infohash is required")
	}
	magnet := raw
	infoHash := ""
	if strings.HasPrefix(strings.ToLower(raw), "magnet:") {
		if u, err := url.Parse(raw); err == nil {
			xt := u.Query().Get("xt")
			if strings.HasPrefix(strings.ToLower(xt), "urn:btih:") {
				infoHash = strings.ToLower(strings.TrimSpace(xt[len("urn:btih:"):]))
			}
		}
	} else {
		infoHash = strings.ToLower(raw)
		magnet = buildMagnetURL(infoHash, "")
	}
	if infoHash == "" {
		return nil, "", fmt.Errorf("invalid magnet or infohash")
	}

	files, err := RegisterTorrServeTorrent(ctx, client, torrServeURL, magnet)
	if err != nil {
		return nil, infoHash, err
	}
	out := make([]TorrServeVideoFile, 0, len(files))
	for _, f := range files {
		kind, ok := videoStreamTypeForPath(f.Path)
		if !ok {
			continue
		}
		if f.Length > 0 && f.Length < 5*1024*1024 {
			continue
		}
		name := path.Base(f.Path)
		streamURL := fmt.Sprintf("/api/proxy/torrserve?hash=%s&index=%d&name=%s",
			infoHash, f.ID, url.QueryEscape(name))
		out = append(out, TorrServeVideoFile{
			ID:         f.ID,
			Name:       name,
			Path:       f.Path,
			SizeBytes:  f.Length,
			StreamURL:  streamURL,
			StreamType: kind,
			Quality:    extractQualityLabel(name),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Path < out[j].Path
	})
	return out, infoHash, nil
}
