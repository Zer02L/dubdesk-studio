package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

var (
	reAudioCyr3    = regexp.MustCompile(`[а-яё]{3,}`)
	reAudioRuWords = regexp.MustCompile(`(?i)\b(?:rus|russian|ru|озвучка|дубляж|anilibria|anidub|shiza|studioband|студийная)\b`)
	reAudioJpWords = regexp.MustCompile(`(?i)\b(?:jpn|jap|japanese|raw|original|оригинал)\b`)
	reAudioEnWords = regexp.MustCompile(`(?i)\b(?:eng|english|dub|dual\s*audio)\b`)
	reAudioExt     = regexp.MustCompile(`(?i)\.(?:mp3|ogg|m4a|wav)$`)
)

func detectAudioTrackLang(name, title string) string {
	combined := strings.ToLower(name + " " + title)
	if reAudioCyr3.MatchString(combined) || reAudioRuWords.MatchString(combined) {
		return "ru"
	}
	if reAudioJpWords.MatchString(combined) {
		return "jp"
	}
	if reAudioEnWords.MatchString(combined) {
		return "en"
	}
	return "unknown"
}

// AudioDiscoveryService discovers online original/dub audio stems and video-derived audio tracks.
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

	cleanEn := strings.Join(strings.Fields(reTitleCleanPunct.ReplaceAllString(titleEn, " ")), " ")
	cleanRu := strings.Join(strings.Fields(reTitleCleanPunct.ReplaceAllString(titleRu, " ")), " ")

	type scoredTrack struct {
		track catalog.OnlineAudioTrack
		rank  int
	}
	var mu sync.Mutex
	var collected []scoredTrack
	seenURLs := make(map[string]struct{})
	var statuses []catalog.ProviderStatus

	var wg sync.WaitGroup

	// 1. Internet Archive mediatype:audio
	wg.Add(1)
	go func() {
		defer wg.Done()
		started := time.Now()
		count := 0
		type iaQuery struct {
			q          string
			preferLang string
		}
		var queries []iaQuery
		if cleanEn != "" {
			queries = append(queries, iaQuery{q: fmt.Sprintf(`mediatype:audio AND title:"%s"`, cleanEn), preferLang: "en"})
		}
		if cleanRu != "" {
			queries = append(queries, iaQuery{q: fmt.Sprintf(`mediatype:audio AND (title:"%s" OR subject:"%s")`, cleanRu, cleanRu), preferLang: "ru"})
		}

		var qwg sync.WaitGroup
		for _, iq := range queries {
			qwg.Add(1)
			go func(item iaQuery) {
				defer qwg.Done()
				var searchResp struct {
					Response struct {
						Docs []iaDoc `json:"docs"`
					} `json:"response"`
				}
				endpoint := fmt.Sprintf("https://archive.org/advancedsearch.php?q=%s&fl[]=identifier,title&sort[]=downloads+desc&rows=4&output=json", url.QueryEscape(item.q))
				if err := doGetJSON(ctx, a.Client, endpoint, nil, &searchResp); err != nil {
					return
				}
				var docs []iaDoc
				for _, d := range searchResp.Response.Docs {
					ref := d.Title
					if ref == "" {
						ref = d.Identifier
					}
					if reNonEpClip.MatchString(ref) || reNSFWBlock.MatchString(ref) {
						continue
					}
					if (titleEn != "" && catalog.ComputeTitleSimilarity(titleEn, ref) >= 0.35) ||
						(titleRu != "" && catalog.ComputeTitleSimilarity(titleRu, ref) >= 0.35) {
						docs = append(docs, d)
						if len(docs) >= 3 {
							break
						}
					}
				}
				for _, doc := range docs {
					var meta struct {
						Result json.RawMessage `json:"result"`
					}
					metaURL := fmt.Sprintf("https://archive.org/metadata/%s/files", url.PathEscape(doc.Identifier))
					if err := doGetJSON(ctx, a.Client, metaURL, nil, &meta); err != nil {
						continue
					}
					var files []iaFile
					_ = json.Unmarshal(meta.Result, &files)

					type audCand struct {
						file    iaFile
						epScore int
						score   int
					}
					var cands []audCand
					for _, f := range files {
						lower := strings.ToLower(f.Name)
						if !strings.HasSuffix(lower, ".mp3") &&
							!strings.HasSuffix(lower, ".ogg") &&
							!strings.HasSuffix(lower, ".m4a") &&
							!strings.HasSuffix(lower, ".wav") &&
							!strings.HasSuffix(lower, ".flac") {
							continue
						}
						sz, _ := strconv.ParseInt(f.Size, 10, 64)
						if sz > 0 && (sz < 200_000 || sz > 130_000_000) {
							continue
						}
						epScore := ScoreEpisodeFilename(f.Name, episode)
						bonus := 0
						if reAudioExt.MatchString(f.Name) {
							bonus = 10
						}
						cands = append(cands, audCand{file: f, epScore: epScore, score: epScore + bonus})
					}
					sort.Slice(cands, func(i, j int) bool { return cands[i].score > cands[j].score })
					for i := 0; i < len(cands) && i < 2; i++ {
						chosen := cands[i]
						segs := strings.Split(chosen.file.Name, "/")
						for si, seg := range segs {
							segs[si] = url.PathEscape(seg)
						}
						audioURL := fmt.Sprintf("https://archive.org/download/%s/%s", url.PathEscape(doc.Identifier), strings.Join(segs, "/"))
						ext := strings.ToUpper(strings.TrimPrefix(path.Ext(chosen.file.Name), "."))
						if ext == "" {
							ext = "MP3"
						}
						lang := detectAudioTrackLang(chosen.file.Name, doc.Title)
						durSec := 0
						if df, err := strconv.ParseFloat(chosen.file.Length, 64); err == nil && df > 0 {
							durSec = int(math.Round(df))
						}
						langRank := 2
						switch {
						case lang == "jp":
							langRank = 0
						case lang == "en":
							langRank = 1
						case item.preferLang == "ru":
							langRank = 3
						}
						epPenalty := 0
						if chosen.epScore < 70 {
							epPenalty = 12
						}
						rank := langRank*10 + epPenalty
						srcLabel := "Internet Archive Audio"
						if doc.Title != "" {
							shortDoc := doc.Title
							if len([]rune(shortDoc)) > 36 {
								shortDoc = string([]rune(shortDoc)[:36])
							}
							srcLabel = "Archive.org · " + shortDoc
						}
						mu.Lock()
						if _, dup := seenURLs[audioURL]; !dup {
							seenURLs[audioURL] = struct{}{}
							count++
							collected = append(collected, scoredTrack{
								rank: rank,
								track: catalog.OnlineAudioTrack{
									ID:            fmt.Sprintf("ia-aud-%s-%s", doc.Identifier, chosen.file.Name),
									Title:         fmt.Sprintf("%s (%s)", strings.TrimSuffix(chosen.file.Name, path.Ext(chosen.file.Name)), ext),
									Provider:      "internet_archive",
									SourceLabel:   srcLabel,
									AudioURL:      audioURL,
									Format:        ext,
									Kind:          "audio",
									Language:      lang,
									Quality:       ext,
									DurationSec:   durSec,
									ProxyRequired: false,
									Score:         max(1, 200-rank),
								},
							})
						}
						mu.Unlock()
					}
				}
			}(iq)
		}
		qwg.Wait()

		mu.Lock()
		statuses = append(statuses, catalog.ProviderStatus{
			Provider:  "internet_archive_audio",
			OK:        true,
			LatencyMs: time.Since(started).Milliseconds(),
			Count:     count,
		})
		mu.Unlock()
	}()

	// 2. Original/Dub video-derived audio from VideoDiscoverer
	if a.Video != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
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
			mu.Lock()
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
			mu.Unlock()
		}()
	}

	wg.Wait()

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
