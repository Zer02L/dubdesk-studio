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
	"regexp"
	"strings"
	"time"
)

var (
	KnabenBaseURLOverride        = ""
	TorrentsCSVBaseURLOverride   = ""
	TokyoToshokanBaseURLOverride = ""

	reTokyoMagnetBTIH = regexp.MustCompile(`(?i)magnet:\?[^"'\s]*xt=urn:btih:([a-f0-9]{40}|[a-z2-7]{32})`)
	reTokyoSize       = regexp.MustCompile(`(?i)Size:\s*([^<\r\n]+)`)
)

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
			Title       string  `json:"title"`
			Hash        string  `json:"hash"`
			Bytes       int64   `json:"bytes"`
			Seeders     int     `json:"seeders"`
			LiveSeeders int     `json:"liveSeeders"`
			Category    string  `json:"category"`
			Details     string  `json:"details"`
			VirusScore  float64 `json:"virusDetection"`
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
		out = append(out, NyaaItem{
			Title:      strings.TrimSpace(h.Title),
			Link:       strings.TrimSpace(h.Details),
			InfoHash:   hash,
			Seeders:    seeders,
			Size:       formatBytesSize(h.Bytes),
			CategoryID: catID,
			Trusted:    reNyaaCleanWebGroup.MatchString(h.Title),
		})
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
		isCleanGroup := reNyaaCleanWebGroup.MatchString(name)
		isRaw := HasRawNoSubMarker(name)
		if !isCleanGroup && !isRaw {
			continue
		}
		catID := "1_2"
		if isRaw {
			catID = "1_4"
		}
		out = append(out, NyaaItem{
			Title:      name,
			InfoHash:   hash,
			Seeders:    t.Seeders,
			Size:       formatBytesSize(t.SizeBytes),
			CategoryID: catID,
			Trusted:    isCleanGroup,
		})
	}
	return out, nil
}
