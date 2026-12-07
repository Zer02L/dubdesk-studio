package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"
)

const DefaultTorrServeURL = "http://127.0.0.1:8090"

// TorrServeFileStat describes a file entry returned by TorrServe /torrents.
type TorrServeFileStat struct {
	ID     int    `json:"id"`
	Path   string `json:"path"`
	Length int64  `json:"length"`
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
