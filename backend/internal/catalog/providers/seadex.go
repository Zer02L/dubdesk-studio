package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var (
	SeaDexBaseURLOverride         = ""
	AniListGraphQLURLOverride     = ""
	seaDexALCacheMu               sync.RWMutex
	seaDexMALToALCache            = make(map[int]int)
)

// SeaDexFile describes a file entry inside a SeaDex torrent record.
type SeaDexFile struct {
	Length int64  `json:"length"`
	Name   string `json:"name"`
}

// SeaDexRelease describes a curated release record from SeaDex (seadex.moe).
type SeaDexRelease struct {
	InfoHash     string
	IsBest       bool
	DualAudio    bool
	ReleaseGroup string
	Tracker      string
	URL          string
	Files        []SeaDexFile
}

type seaDexEntriesResp struct {
	Items []struct {
		AlID   int `json:"alID"`
		Expand struct {
			Trs []struct {
				InfoHash     string       `json:"infoHash"`
				IsBest       bool         `json:"isBest"`
				DualAudio    bool         `json:"dualAudio"`
				ReleaseGroup string       `json:"releaseGroup"`
				Tracker      string       `json:"tracker"`
				URL          string       `json:"url"`
				Files        []SeaDexFile `json:"files"`
			} `json:"trs"`
		} `json:"expand"`
	} `json:"items"`
}

// ResolveAniListIDFromMAL resolves a MyAnimeList ID to an AniList ID using AniList GraphQL.
func ResolveAniListIDFromMAL(ctx context.Context, client *http.Client, malID int) (int, error) {
	if malID <= 0 {
		return 0, fmt.Errorf("invalid malID")
	}
	seaDexALCacheMu.RLock()
	if alID, ok := seaDexMALToALCache[malID]; ok {
		seaDexALCacheMu.RUnlock()
		if alID <= 0 {
			return 0, fmt.Errorf("anilist id not found for mal %d", malID)
		}
		return alID, nil
	}
	seaDexALCacheMu.RUnlock()

	if client == nil {
		client = &http.Client{Timeout: 6 * time.Second}
	}
	endpoint := "https://graphql.anilist.co"
	if AniListGraphQLURLOverride != "" {
		endpoint = strings.TrimRight(AniListGraphQLURLOverride, "/")
	}
	payload, err := json.Marshal(map[string]any{
		"query":     "query ($idMal: Int) { Media(idMal: $idMal, type: ANIME) { id } }",
		"variables": map[string]int{"idMal": malID},
	})
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", defaultUserAgent)

	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("anilist status %d", resp.StatusCode)
	}
	var parsed struct {
		Data struct {
			Media struct {
				ID int `json:"id"`
			} `json:"Media"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return 0, err
	}
	alID := parsed.Data.Media.ID
	seaDexALCacheMu.Lock()
	seaDexMALToALCache[malID] = alID
	seaDexALCacheMu.Unlock()
	if alID <= 0 {
		return 0, fmt.Errorf("anilist id not found for mal %d", malID)
	}
	return alID, nil
}

// FetchSeaDexReleasesByAniList queries seadex.moe for curated best releases by AniList ID.
func FetchSeaDexReleasesByAniList(ctx context.Context, client *http.Client, alID int) ([]SeaDexRelease, error) {
	if alID <= 0 {
		return nil, nil
	}
	if client == nil {
		client = &http.Client{Timeout: 6 * time.Second}
	}
	base := "https://seadex.moe"
	if SeaDexBaseURLOverride != "" {
		base = strings.TrimRight(SeaDexBaseURLOverride, "/")
	}
	endpoint := fmt.Sprintf("%s/api/collections/entries/records?filter=%s&expand=trs",
		base, url.QueryEscape(fmt.Sprintf("(alID=%d)", alID)))

	var data seaDexEntriesResp
	if err := doGetJSON(ctx, client, endpoint, nil, &data); err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	var out []SeaDexRelease
	for _, entry := range data.Items {
		for _, tr := range entry.Expand.Trs {
			h := strings.ToLower(strings.TrimSpace(tr.InfoHash))
			if len(h) != 40 {
				continue
			}
			if _, ok := seen[h]; ok {
				continue
			}
			seen[h] = struct{}{}
			out = append(out, SeaDexRelease{
				InfoHash:     h,
				IsBest:       tr.IsBest,
				DualAudio:    tr.DualAudio,
				ReleaseGroup: strings.TrimSpace(tr.ReleaseGroup),
				Tracker:      strings.TrimSpace(tr.Tracker),
				URL:          strings.TrimSpace(tr.URL),
				Files:        tr.Files,
			})
		}
	}
	return out, nil
}

// FetchSeaDexReleasesByMAL resolves MAL ID -> AniList ID and fetches SeaDex curated releases.
func FetchSeaDexReleasesByMAL(ctx context.Context, client *http.Client, malID int) ([]SeaDexRelease, error) {
	alID, err := ResolveAniListIDFromMAL(ctx, client, malID)
	if err != nil || alID <= 0 {
		return nil, err
	}
	return FetchSeaDexReleasesByAniList(ctx, client, alID)
}
