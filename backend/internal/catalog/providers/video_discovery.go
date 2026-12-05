package providers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

func catalogComputeTitleSimilarity(a, b string) float64 {
	return catalog.ComputeTitleSimilarity(a, b)
}

var (
	reTitleCleanPunct = regexp.MustCompile(`["':!?]`)
	reJaCleanPunct    = regexp.MustCompile(`["'「」『』:!?]`)
	reRomajiTail      = regexp.MustCompile(`(?i)\bno\s+([a-z]{5,})$`)
)

// VideoDiscoveryService aggregates 6 online anime/series/movie video providers concurrently.
type VideoDiscoveryService struct {
	Client           *http.Client
	AniLibriaBaseURL string
	FFprobePath      string
}

func NewVideoDiscoveryService(client *http.Client, anilibriaBaseURL, ffprobePath string) *VideoDiscoveryService {
	if anilibriaBaseURL == "" {
		anilibriaBaseURL = "https://anilibria.top/api/v1"
	}
	return &VideoDiscoveryService{
		Client:           client,
		AniLibriaBaseURL: strings.TrimRight(anilibriaBaseURL, "/"),
		FFprobePath:      ffprobePath,
	}
}

func (v *VideoDiscoveryService) SearchVideos(ctx context.Context, q catalog.VideoQuery) ([]catalog.OnlineVideoSource, []catalog.ProviderStatus, error) {
	titleEn := strings.TrimSpace(q.TitleEn)
	if titleEn == "" {
		titleEn = strings.TrimSpace(q.Title)
	}
	titleRu := strings.TrimSpace(q.TitleRu)
	titleRomaji := strings.TrimSpace(q.TitleRomaji)
	titleJa := strings.TrimSpace(q.TitleJa)
	season := max(1, q.Season)
	episode := max(1, q.Episode)
	isMovie := q.Type == "movie"
	isSeries := q.Type == "series"
	isAnime := q.Type == "anime" || q.MALID > 0 || q.AniLibriaID > 0 || (!isMovie && !isSeries && q.IMDbID == "")

	cleanEn := strings.Join(strings.Fields(reTitleCleanPunct.ReplaceAllString(titleEn, " ")), " ")
	shortEn := cleanEn
	if before, _, ok := strings.Cut(titleEn, ":"); ok {
		shortEn = strings.Join(strings.Fields(reTitleCleanPunct.ReplaceAllString(before, " ")), " ")
	}
	cleanJa := strings.Join(strings.Fields(reJaCleanPunct.ReplaceAllString(titleJa, " ")), " ")
	romajiTail := ""
	if m := reRomajiTail.FindStringSubmatch(cleanEn); len(m) > 1 {
		romajiTail = strings.TrimSpace(m[1])
	}

	seenCore := make(map[string]struct{})
	var coreTerms []string
	for _, s := range []string{shortEn, cleanEn, titleRomaji, romajiTail} {
		if len([]rune(strings.TrimSpace(s))) < 3 {
			continue
		}
		k := strings.ToLower(s)
		if _, ok := seenCore[k]; ok {
			continue
		}
		seenCore[k] = struct{}{}
		coreTerms = append(coreTerms, s)
	}

	type providerRun struct {
		name    string
		timeout time.Duration
		fn      func(pctx context.Context) []RankedVideoCandidate
	}

	runs := make([]providerRun, 0, 8)

	// 0. AniLibria direct HLS (reference RU dub + clean HLS streams)
	if !q.OriginalOnly && isAnime && (q.AniLibriaID > 0 || titleRu != "" || titleEn != "") {
		runs = append(runs, providerRun{
			name:    "anilibria",
			timeout: 6 * time.Second,
			fn: func(pctx context.Context) []RankedVideoCandidate {
				var rel *AniLibriaRelease
				if q.AniLibriaID > 0 {
					rel, _ = GetAniLibriaReleaseByID(pctx, v.Client, v.AniLibriaBaseURL, q.AniLibriaID)
				} else {
					rel = FindMatchingAniLibriaRelease(pctx, v.Client, v.AniLibriaBaseURL, titleEn, titleRu, 0, season, isMovie)
				}
				if rel == nil {
					return nil
				}
				var out []RankedVideoCandidate
				for _, ep := range rel.Episodes {
					epNum := int(math.Round(ep.Ordinal))
					if epNum != episode {
						continue
					}
					streamURL := ep.HLS1080
					qual := "1080p"
					if streamURL == "" {
						streamURL = ep.HLS720
						qual = "720p"
					}
					if streamURL == "" {
						streamURL = ep.HLS480
						qual = "480p"
					}
					if streamURL == "" {
						continue
					}
					epTitle := strings.TrimSpace(ep.Name)
					if epTitle == "" {
						epTitle = fmt.Sprintf("Серия %d", epNum)
					}
					out = append(out, RankedVideoCandidate{
						Rank: 180,
						Source: catalog.OnlineVideoSource{
							ID:              fmt.Sprintf("anilibria-%d-e%d", rel.ID, epNum),
							Title:           fmt.Sprintf("Озвучка RU (AniLibria %s HLS) · %s · %s", qual, rel.Name.Main, epTitle),
							Provider:        "anilibria",
							SourceSite:      "anilibria.top",
							SourceLabel:     "anilibria.top (AniLibria · RU озвучка)",
							StreamURL:       streamURL,
							StreamType:      "hls",
							Quality:         qual,
							AudioType:       "dub",
							AudioLabel:      "AniLibria RU",
							Language:        "ru",
							SubtitleMode:    "none",
							Codec:           "HLS",
							ExactMatch:      true,
							IsOriginalAudio: false,
							HasRussianDub:   true,
							HasSubtitles:    false,
							ProxyRequired:   false,
							DurationSec:     int(math.Round(ep.Duration)),
						},
					})
				}
				return out
			},
		})
	}

	// 1. AniSub.tv — Clean RAW H.264 / HLS + synced VTT
	if isAnime {
		runs = append(runs, providerRun{
			name:    "anisubtv",
			timeout: 9 * time.Second,
			fn: func(pctx context.Context) []RankedVideoCandidate {
				res := SearchAnisubTvEpisode(pctx, v.Client, titleEn, titleRomaji, titleRu, titleJa, season, episode, isAnime, isMovie)
				if res == nil {
					return nil
				}
				epSuffix := ""
				if res.EpisodeTitle != "" {
					epSuffix = " · " + res.EpisodeTitle
				}
				subURL := ""
				for _, st := range res.Subtitles {
					if st.Lang == "ru" {
						subURL = st.URL
						break
					}
				}
				if subURL == "" && len(res.Subtitles) > 0 {
					subURL = res.Subtitles[0].URL
				}
				codec := "H.264"
				if res.Kind == "hls" {
					codec = "HLS"
				}
				return []RankedVideoCandidate{{
					Rank: 8,
					Source: catalog.OnlineVideoSource{
						ID:              fmt.Sprintf("anisubtv-%s-e%d", res.Slug, episode),
						Title:           fmt.Sprintf("Без субтитров (anisub.tv) · Оригинал JP (%s %s) · %s%s", res.Quality, strings.ToUpper(res.Kind), res.Title, epSuffix),
						Provider:        "anisubtv",
						SourceSite:      "anisub.tv",
						SourceLabel:     "anisub.tv (Оригинал JP, без субт.)",
						StreamURL:       res.VideoURL,
						StreamType:      res.Kind,
						Quality:         res.Quality,
						AudioType:       "original",
						AudioLabel:      "Оригинал JP",
						Language:        "jp",
						SubtitleMode:    "none",
						SubtitleURL:     subURL,
						Referer:         "https://anisub.tv/",
						Codec:           codec,
						ExactMatch:      true,
						IsOriginalAudio: true,
						HasSubtitles:    false,
						ProxyRequired:   true,
					},
				}}
			},
		})
	}

	// 2. Internet Archive
	if len(coreTerms) > 0 || len([]rune(cleanJa)) >= 2 {
		runs = append(runs, providerRun{
			name:    "internet_archive",
			timeout: 6 * time.Second,
			fn: func(pctx context.Context) []RankedVideoCandidate {
				return SearchInternetArchiveEpisodes(pctx, v.Client, v.FFprobePath, coreTerms, cleanJa, season, episode, isAnime, isMovie)
			},
		})
	}

	// 3 & 4. OtakuJoy & AnimeJoy
	if isAnime && (titleRu != "" || titleEn != "" || titleRomaji != "") {
		for _, site := range []struct {
			key  string
			host string
			name string
		}{
			{"otakujoy", "otakujoy.fun", "OtakuJoy"},
			{"animejoy", "animejoy.ru", "AnimeJoy"},
		} {
			s := site
			runs = append(runs, providerRun{
				name:    s.key,
				timeout: 6 * time.Second,
				fn: func(pctx context.Context) []RankedVideoCandidate {
					list := SearchJoySiteEpisodes(pctx, v.Client, s.host, s.name, titleEn, titleRomaji, titleRu, season, episode, isAnime)
					out := make([]RankedVideoCandidate, 0, len(list))
					for _, item := range list {
						fmtBadge := item.Quality + " " + strings.ToUpper(item.Kind)
						if strings.EqualFold(item.Quality, item.Kind) {
							fmtBadge = strings.ToUpper(item.Kind)
						}
						codec := "H.264"
						if item.Kind == "hls" {
							codec = "HLS"
						}
						out = append(out, RankedVideoCandidate{
							Rank: item.TierRank,
							Source: catalog.OnlineVideoSource{
								ID:              item.ID,
								Title:           fmt.Sprintf("RU субтитры · Оригинал JP (%s) · %s", fmtBadge, item.PlayerLabel),
								Provider:        s.key,
								SourceSite:      s.host,
								SourceLabel:     fmt.Sprintf("%s (Оригинал JP + RU субт.)", s.host),
								StreamURL:       item.URL,
								StreamType:      item.Kind,
								Quality:         item.Quality,
								AudioType:       "original",
								AudioLabel:      "Оригинал JP",
								Language:        "jp",
								SubtitleMode:    "ru",
								Referer:         "https://" + s.host + "/",
								Codec:           codec,
								ExactMatch:      true,
								IsOriginalAudio: true,
								HasSubtitles:    true,
								ProxyRequired:   true,
							},
						})
					}
					return out
				},
			})
		}
	}

	// 5. Old YummyAnime (Kodik)
	if (isAnime || isMovie) && (titleEn != "" || titleRu != "" || titleRomaji != "") {
		runs = append(runs, providerRun{
			name:    "kodik_yummy",
			timeout: 9 * time.Second,
			fn: func(pctx context.Context) []RankedVideoCandidate {
				list := SearchYummyKodikEpisodes(pctx, v.Client, titleEn, titleRomaji, titleRu, q.MALID, season, episode, isAnime, isMovie)
				return yummyListToCandidates("kodik_yummy", "old.yummyani.me", list)
			},
		})
	}

	// 6. YummyAnime.tv (Kodik)
	if (isAnime || isMovie) && (titleRu != "" || titleEn != "" || titleRomaji != "") {
		runs = append(runs, providerRun{
			name:    "yummyanime_tv",
			timeout: 9 * time.Second,
			fn: func(pctx context.Context) []RankedVideoCandidate {
				list := SearchYummyAnimeTVEpisodes(pctx, v.Client, titleEn, titleRomaji, titleRu, season, episode, isAnime, isMovie)
				return yummyListToCandidates("yummyanime_tv", "yummyanime.tv", list)
			},
		})
	}

	// 7. Rutube HLS
	if !isMovie && (titleRu != "" || titleEn != "") {
		runs = append(runs, providerRun{
			name:    "rutube",
			timeout: 6 * time.Second,
			fn: func(pctx context.Context) []RankedVideoCandidate {
				list := SearchRutubeOriginalSubbedEpisodes(pctx, v.Client, titleRu, titleEn, season, episode, isAnime)
				out := make([]RankedVideoCandidate, 0, len(list))
				for _, rt := range list {
					out = append(out, RankedVideoCandidate{
						Rank: rt.TierRank,
						Source: catalog.OnlineVideoSource{
							ID:              "rutube-" + rt.ID,
							Title:           fmt.Sprintf("%s · Оригинал JP (HLS) · %s", rt.LabelTag, rt.Title),
							Provider:        "rutube",
							SourceSite:      "rutube.ru",
							SourceLabel:     "rutube.ru (Rutube HLS)",
							StreamURL:       rt.M3U8URL,
							StreamType:      "hls",
							Quality:         "HD",
							AudioType:       "original",
							AudioLabel:      "Оригинал JP",
							Language:        "jp",
							SubtitleMode:    rt.SubtitleMode,
							Referer:         "https://rutube.ru/",
							Codec:           "HLS",
							ExactMatch:      true,
							IsOriginalAudio: true,
							HasSubtitles:    rt.SubtitleMode != "none",
							ProxyRequired:   true,
							DurationSec:     rt.DurationSec,
						},
					})
				}
				return out
			},
		})
	}

	perProvider := make([][]RankedVideoCandidate, len(runs))
	statuses := make([]catalog.ProviderStatus, len(runs))
	var wg sync.WaitGroup
	for i, run := range runs {
		wg.Add(1)
		go func(idx int, pr providerRun) {
			defer wg.Done()
			started := time.Now()
			timeout := pr.timeout
			if timeout <= 0 {
				timeout = 7 * time.Second
			}
			pctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			list := pr.fn(pctx)
			perProvider[idx] = list
			statuses[idx] = catalog.ProviderStatus{
				Provider:  pr.name,
				OK:        true,
				LatencyMs: time.Since(started).Milliseconds(),
				Count:     len(list),
			}
		}(i, run)
	}
	wg.Wait()

	var all []RankedVideoCandidate
	for _, list := range perProvider {
		all = append(all, list...)
	}
	return DedupeAndSortVideoSources(all), statuses, nil
}

func yummyListToCandidates(providerKey, domainTag string, list []YummyKodikEpisodeResult) []RankedVideoCandidate {
	out := make([]RankedVideoCandidate, 0, len(list))
	for _, item := range list {
		tag := "RU субтитры"
		sourceLabel := fmt.Sprintf("%s (Kodik · Оригинал + субт.)", domainTag)
		if item.SubtitleMode == "none" {
			tag = "Без субтитров (Оригинал)"
			sourceLabel = fmt.Sprintf("%s (Оригинал, без субт.)", domainTag)
		}
		out = append(out, RankedVideoCandidate{
			Rank: item.TierRank,
			Source: catalog.OnlineVideoSource{
				ID:              item.ID,
				Title:           fmt.Sprintf("%s · Оригинал JP (%s HLS) · %s · %s", tag, item.Quality, domainTag, item.DubLabel),
				Provider:        providerKey,
				SourceSite:      domainTag,
				SourceLabel:     sourceLabel,
				StreamURL:       item.URL,
				StreamType:      "hls",
				Quality:         item.Quality,
				AudioType:       "original",
				AudioLabel:      "Оригинал JP",
				Language:        "jp",
				SubtitleMode:    item.SubtitleMode,
				Referer:         "https://" + domainTag + "/",
				Codec:           "HLS",
				ExactMatch:      true,
				IsOriginalAudio: true,
				HasSubtitles:    item.SubtitleMode != "none",
				ProxyRequired:   true,
			},
		})
	}
	return out
}
