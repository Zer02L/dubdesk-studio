package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

// ResolveConsumetURL normalizes the configured Consumet base URL (empty disables the provider).
func ResolveConsumetURL(explicit string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(explicit), "/")
	if trimmed == "" || strings.EqualFold(trimmed, "off") || strings.EqualFold(trimmed, "disabled") {
		return ""
	}
	return trimmed
}

type consumetSearchResp struct {
	Results []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Sub   int    `json:"sub"`
	} `json:"results"`
}

type consumetInfoResp struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Episodes []struct {
		ID     string  `json:"id"`
		Number float64 `json:"number"`
		Title  string  `json:"title"`
	} `json:"episodes"`
}

type consumetWatchResp struct {
	Headers struct {
		Referer string `json:"Referer"`
	} `json:"headers"`
	Sources []struct {
		URL     string `json:"url"`
		IsM3U8  bool   `json:"isM3U8"`
		Quality string `json:"quality"`
	} `json:"sources"`
	Subtitles []struct {
		URL  string `json:"url"`
		Lang string `json:"lang"`
	} `json:"subtitles"`
}

// SearchConsumetEpisodes queries a configured self-hosted Consumet instance (/anime/zoro)
// for clean HLS (.m3u8) streams with separate .vtt/.ass subtitle tracks (no hardcoded subs).
func SearchConsumetEpisodes(
	ctx context.Context,
	client *http.Client,
	consumetURL string,
	coreTerms []string,
	episode int,
) []RankedVideoCandidate {
	base := ResolveConsumetURL(consumetURL)
	if base == "" || len(coreTerms) == 0 {
		return nil
	}
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}

	var bestID, bestTitle string
	bestSim := 0.0
	for _, term := range coreTerms {
		searchURL := fmt.Sprintf("%s/anime/zoro/%s", base, url.PathEscape(strings.TrimSpace(term)))
		var sr consumetSearchResp
		if err := doGetJSON(ctx, client, searchURL, nil, &sr); err != nil {
			continue
		}
		for _, item := range sr.Results {
			if item.ID == "" {
				continue
			}
			sim := catalogComputeTitleSimilarity(term, item.Title)
			if sim > bestSim {
				bestSim = sim
				bestID = item.ID
				bestTitle = item.Title
			}
		}
		if bestSim >= 0.75 {
			break
		}
	}
	if bestID == "" || bestSim < 0.35 {
		return nil
	}

	infoURL := fmt.Sprintf("%s/anime/zoro/info?id=%s", base, url.QueryEscape(bestID))
	var info consumetInfoResp
	if err := doGetJSON(ctx, client, infoURL, nil, &info); err != nil {
		return nil
	}

	var epID, epTitle string
	targetEp := max(1, episode)
	for _, ep := range info.Episodes {
		if int(ep.Number+0.01) == targetEp {
			epID = ep.ID
			epTitle = ep.Title
			break
		}
	}
	if epID == "" && len(info.Episodes) >= targetEp {
		epID = info.Episodes[targetEp-1].ID
		epTitle = info.Episodes[targetEp-1].Title
	}
	if epID == "" {
		return nil
	}

	watchURL := fmt.Sprintf("%s/anime/zoro/watch?episodeId=%s", base, url.QueryEscape(epID))
	var watch consumetWatchResp
	if err := doGetJSON(ctx, client, watchURL, nil, &watch); err != nil {
		return nil
	}

	subURL := ""
	for _, st := range watch.Subtitles {
		langLower := strings.ToLower(st.Lang)
		if strings.Contains(langLower, "rus") || langLower == "ru" {
			subURL = st.URL
			break
		}
	}
	if subURL == "" {
		for _, st := range watch.Subtitles {
			langLower := strings.ToLower(st.Lang)
			if strings.Contains(langLower, "eng") || langLower == "en" {
				subURL = st.URL
				break
			}
		}
	}
	if subURL == "" && len(watch.Subtitles) > 0 {
		for _, st := range watch.Subtitles {
			if strings.ToLower(strings.TrimSpace(st.Lang)) != "thumbnails" && st.URL != "" {
				subURL = st.URL
				break
			}
		}
	}

	type consumetSrc struct {
		url        string
		streamType string
		codec      string
		quality    string
		height     int
	}
	var filtered []consumetSrc
	has720OrAuto := false
	for _, src := range watch.Sources {
		streamURL := strings.TrimSpace(src.URL)
		if streamURL == "" {
			continue
		}
		streamType := "mp4"
		codec := "H.264"
		if src.IsM3U8 || strings.Contains(strings.ToLower(streamURL), ".m3u8") {
			streamType = "hls"
			codec = "HLS"
		}
		quality := strings.TrimSpace(src.Quality)
		h := ParseVideoQualityHeight(quality)
		if h == 0 {
			h = ParseVideoQualityHeight(streamURL)
		}
		if h > 0 && h < 460 {
			continue
		}
		isAuto := quality == "" || strings.EqualFold(quality, "default") || strings.EqualFold(quality, "auto")
		if isAuto {
			quality = "1080p"
			has720OrAuto = true
		} else if h >= 700 {
			has720OrAuto = true
		}
		filtered = append(filtered, consumetSrc{
			url:        streamURL,
			streamType: streamType,
			codec:      codec,
			quality:    quality,
			height:     h,
		})
	}
	if has720OrAuto {
		onlyHD := make([]consumetSrc, 0, len(filtered))
		for _, s := range filtered {
			if s.height > 0 && s.height < 700 {
				continue
			}
			onlyHD = append(onlyHD, s)
		}
		filtered = onlyHD
	}

	var out []RankedVideoCandidate
	for idx, src := range filtered {
		epSuffix := ""
		if epTitle != "" {
			epSuffix = " · " + epTitle
		}
		title := bestTitle
		if title == "" {
			title = info.Title
		}
		out = append(out, RankedVideoCandidate{
			Rank: 7 + idx,
			Source: catalog.OnlineVideoSource{
				ID:              "consumet-" + strconv.Itoa(targetEp) + "-" + strconv.Itoa(idx),
				Title:           fmt.Sprintf("Без субтитров (Consumet HLS) · Оригинал JP (%s %s) · %s%s", src.quality, src.codec, title, epSuffix),
				Provider:        "consumet",
				SourceSite:      "consumet",
				SourceLabel:     "Consumet (Оригинал JP, софтсаб)",
				StreamURL:       src.url,
				StreamType:      src.streamType,
				Quality:         src.quality,
				AudioType:       "original",
				AudioLabel:      "Оригинал JP",
				Language:        "jp",
				SubtitleMode:    "none",
				SubtitleURL:     subURL,
				Referer:         watch.Headers.Referer,
				Codec:           src.codec,
				ExactMatch:      bestSim >= 0.75,
				IsOriginalAudio: true,
				HasSubtitles:    false,
				ProxyRequired:   watch.Headers.Referer != "",
			},
		})
	}
	return out
}
