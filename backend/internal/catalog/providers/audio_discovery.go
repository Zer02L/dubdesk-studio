package providers

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

// AudioDiscoveryService discovers online original/dub video-derived audio tracks.
type AudioDiscoveryService struct {
	Client *http.Client
	Video  catalog.VideoDiscoverer
}

func NewAudioDiscoveryService(client *http.Client, video catalog.VideoDiscoverer) *AudioDiscoveryService {
	return &AudioDiscoveryService{Client: client, Video: video}
}

func (a *AudioDiscoveryService) SearchAudio(ctx context.Context, q catalog.AudioQuery) ([]catalog.OnlineAudioTrack, []catalog.ProviderStatus, error) {
	titleEn := strings.TrimSpace(q.TitleEn)
	if titleEn == "" {
		titleEn = strings.TrimSpace(q.Title)
	}
	titleRu := strings.TrimSpace(q.TitleRu)
	if titleEn == "" && titleRu == "" {
		return []catalog.OnlineAudioTrack{}, []catalog.ProviderStatus{}, nil
	}
	season := max(1, q.Season)
	episode := max(1, q.Episode)

	type scoredTrack struct {
		track catalog.OnlineAudioTrack
		rank  int
	}
	var collected []scoredTrack
	seenURLs := make(map[string]struct{})
	var statuses []catalog.ProviderStatus

	// Original/Dub video-derived audio from VideoDiscoverer
	if a.Video != nil {
		started := time.Now()
		videos, _, _ := a.Video.SearchVideos(ctx, catalog.VideoQuery{
			TitleEn:      titleEn,
			TitleRu:      titleRu,
			IMDbID:       q.IMDbID,
			MALID:        q.MALID,
			AniLibriaID:  q.AniLibriaID,
			Season:       season,
			Episode:      episode,
			Type:         "anime",
			OriginalOnly: false,
		})
		count := 0
		for _, v := range videos {
			if v.StreamType != "mp4" && v.StreamType != "hls" {
				continue
			}
			if _, dup := seenURLs[v.StreamURL]; dup {
				continue
			}
			seenURLs[v.StreamURL] = struct{}{}
			fmtLabel := "MP4 → Audio"
			if v.StreamType == "hls" {
				fmtLabel = "HLS → Audio"
			}
			lang := v.Language
			if lang == "" {
				lang = "jp"
			}
			rank := 2
			prefix := "Оригинальная дорожка"
			if v.HasRussianDub {
				rank = 25
				prefix = "Озвучка RU (референс)"
			}
			collected = append(collected, scoredTrack{
				rank: rank,
				track: catalog.OnlineAudioTrack{
					ID:            "vid-aud-" + v.ID,
					Title:         fmt.Sprintf("%s: %s", prefix, v.Title),
					Provider:      v.Provider,
					SourceLabel:   v.SourceLabel,
					AudioURL:      v.StreamURL,
					Format:        fmtLabel,
					Kind:          "video-audio",
					Language:      lang,
					Quality:       v.Quality,
					DurationSec:   v.DurationSec,
					ProxyRequired: true,
					Score:         v.Score,
				},
			})
			count++
			if count >= 6 {
				break
			}
		}
		statuses = append(statuses, catalog.ProviderStatus{
			Provider:  "video_audio",
			OK:        true,
			LatencyMs: time.Since(started).Milliseconds(),
			Count:     count,
		})
	}

	sort.SliceStable(collected, func(i, j int) bool {
		if collected[i].rank != collected[j].rank {
			return collected[i].rank < collected[j].rank
		}
		return collected[i].track.Score > collected[j].track.Score
	})
	limit := min(12, len(collected))
	out := make([]catalog.OnlineAudioTrack, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, collected[i].track)
	}
	return out, statuses, nil
}
