package providers

import (
	"context"
	"fmt"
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

type cachedTorrServeAlive struct {
	alive     bool
	expiresAt time.Time
}

// VideoDiscoveryService aggregates online anime/series/movie video provider runs concurrently.
type VideoDiscoveryService struct {
	Client           *http.Client
	AniLibriaBaseURL string
	FFprobePath      string
	TorrServeURL     string
	ConsumetURL      string

	yaniCache *yaniVideosCache
	tsMu      sync.Mutex
	tsAlive   map[string]cachedTorrServeAlive
}

func NewVideoDiscoveryService(client *http.Client, anilibriaBaseURL, ffprobePath string) *VideoDiscoveryService {
	if anilibriaBaseURL == "" {
		anilibriaBaseURL = "https://anilibria.top/api/v1"
	}
	return &VideoDiscoveryService{
		Client:           client,
		AniLibriaBaseURL: strings.TrimRight(anilibriaBaseURL, "/"),
		FFprobePath:      ffprobePath,
		TorrServeURL:     DefaultTorrServeURL,
		yaniCache:        newYaniVideosCache(),
		tsAlive:          make(map[string]cachedTorrServeAlive),
	}
}

func (v *VideoDiscoveryService) isTorrServeReachable(ctx context.Context) bool {
	tsURL := strings.TrimSpace(v.TorrServeURL)
	if tsURL == "" {
		return false
	}
	v.tsMu.Lock()
	if v.tsAlive != nil {
		if entry, ok := v.tsAlive[tsURL]; ok && time.Now().Before(entry.expiresAt) {
			v.tsMu.Unlock()
			return entry.alive
		}
	}
	v.tsMu.Unlock()

	alive := CheckTorrServeAlive(ctx, v.Client, tsURL)
	ttl := 30 * time.Second
	if alive {
		ttl = 15 * time.Second
	}
	v.tsMu.Lock()
	if v.tsAlive == nil {
		v.tsAlive = make(map[string]cachedTorrServeAlive)
	}
	v.tsAlive[tsURL] = cachedTorrServeAlive{alive: alive, expiresAt: time.Now().Add(ttl)}
	v.tsMu.Unlock()
	return alive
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
	if len(coreTerms) == 0 && len([]rune(titleRu)) >= 2 {
		coreTerms = append(coreTerms, titleRu)
	}

	type providerRun struct {
		name    string
		timeout time.Duration
		fn      func(pctx context.Context) []RankedVideoCandidate
	}

	runs := make([]providerRun, 0, 8)

	// 0. SeaDex + Nyaa.si + Tokyo Toshokan + TorrServe RAM-stream (optional, active when TorrServe is reachable)
	if isAnime && v.TorrServeURL != "" && (len(coreTerms) > 0 || len([]rune(cleanJa)) >= 2 || q.MALID > 0) && v.isTorrServeReachable(ctx) {
		runs = append(runs, providerRun{
			name:    "nyaa_torrserve",
			timeout: 10 * time.Second,
			fn: func(pctx context.Context) []RankedVideoCandidate {
				return SearchNyaaTorrServeEpisodesWithMAL(pctx, v.Client, v.TorrServeURL, coreTerms, cleanJa, season, episode, isMovie, int(q.MALID))
			},
		})
	}

	// 0b. Self-hosted Consumet (clean HLS + VTT/ASS softsubs, active when DUBDESK_CONSUMET_URL is set)
	if isAnime && v.ConsumetURL != "" && len(coreTerms) > 0 {
		runs = append(runs, providerRun{
			name:    "consumet",
			timeout: 9 * time.Second,
			fn: func(pctx context.Context) []RankedVideoCandidate {
				return SearchConsumetEpisodes(pctx, v.Client, v.ConsumetURL, coreTerms, episode)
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
						Qualities:       res.Qualities,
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

	// 3 & 4. OtakuJoy & AnimeJoy (with mirror fan-out)
	if isAnime && (titleRu != "" || titleEn != "" || titleRomaji != "") {
		joyListToCandidates := func(providerKey, defaultSite string, list []JoySiteEpisodeResult) []RankedVideoCandidate {
			out := make([]RankedVideoCandidate, 0, len(list))
			for _, item := range list {
				siteHost := item.SiteHost
				if siteHost == "" {
					siteHost = defaultSite
				}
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
						Provider:        providerKey,
						SourceSite:      siteHost,
						SourceLabel:     fmt.Sprintf("%s (Оригинал JP + RU субт.)", siteHost),
						StreamURL:       item.URL,
						StreamType:      item.Kind,
						Quality:         item.Quality,
						Qualities:       item.Qualities,
						AudioType:       "original",
						AudioLabel:      "Оригинал JP",
						Language:        "jp",
						SubtitleMode:    "ru",
						Referer:         "https://" + siteHost + "/",
						Codec:           codec,
						ExactMatch:      true,
						IsOriginalAudio: true,
						HasSubtitles:    true,
						ProxyRequired:   true,
					},
				})
			}
			return out
		}

		runs = append(runs, providerRun{
			name:    "otakujoy",
			timeout: 6 * time.Second,
			fn: func(pctx context.Context) []RankedVideoCandidate {
				list := SearchJoySiteEpisodes(pctx, v.Client, "otakujoy.fun", "OtakuJoy", titleEn, titleRomaji, titleRu, season, episode, isAnime)
				return joyListToCandidates("otakujoy", "otakujoy.fun", list)
			},
		})
		runs = append(runs, providerRun{
			name:    "animejoy",
			timeout: 6 * time.Second,
			fn: func(pctx context.Context) []RankedVideoCandidate {
				list := SearchAnimeJoyMirrorsEpisodes(pctx, v.Client, titleEn, titleRomaji, titleRu, season, episode, isAnime)
				return joyListToCandidates("animejoy", "animejoy.ru", list)
			},
		})
	}

	// 5. ru.yummyani.me (Aksor 1080p DASH->HLS & Kodik 720p+ HLS)
	if (isAnime || isMovie) && (titleEn != "" || titleRu != "" || titleRomaji != "") {
		runs = append(runs, providerRun{
			name:    "ru_yummyanime",
			timeout: 9 * time.Second,
			fn: func(pctx context.Context) []RankedVideoCandidate {
				list := searchRuYummyAnimeEpisodesWithCache(pctx, v.Client, v.yaniCache, titleEn, titleRomaji, titleRu, q.MALID, season, episode, isAnime, isMovie)
				return yummyListToCandidates("ru_yummyanime", "ru.yummyani.me", list)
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
					quality := rt.Quality
					if quality == "" {
						quality = "HD"
					}
					out = append(out, RankedVideoCandidate{
						Rank: rt.TierRank,
						Source: catalog.OnlineVideoSource{
							ID:              "rutube-" + rt.ID,
							Title:           fmt.Sprintf("%s · Оригинал JP (%s HLS) · %s", rt.LabelTag, quality, rt.Title),
							Provider:        "rutube",
							SourceSite:      "rutube.ru",
							SourceLabel:     "rutube.ru (Rutube HLS)",
							StreamURL:       rt.M3U8URL,
							StreamType:      "hls",
							Quality:         quality,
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

	// 8. Jutsu TV (Kodik HLS behind jutsu.tv player)
	if isAnime && (titleRu != "" || titleEn != "" || titleRomaji != "") {
		runs = append(runs, providerRun{
			name:    "jutsu_tv",
			timeout: 9 * time.Second,
			fn: func(pctx context.Context) []RankedVideoCandidate {
				list := SearchJutsuTVEpisodes(pctx, v.Client, titleEn, titleRomaji, titleRu, season, episode, isAnime, isMovie)
				out := make([]RankedVideoCandidate, 0, len(list))
				for _, item := range list {
					if !item.Original {
						continue
					}
					out = append(out, RankedVideoCandidate{
						Rank: item.TierRank,
						Source: catalog.OnlineVideoSource{
							ID:              item.ID,
							Title:           fmt.Sprintf("Оригинал JP (%s HLS) · jutsu.tv · %s", item.Quality, item.Label),
							Provider:        "jutsu_tv",
							SourceSite:      "jutsu.tv",
							SourceLabel:     "jutsu.tv (Kodik · " + item.Label + ")",
							StreamURL:       item.URL,
							StreamType:      "hls",
							Quality:         item.Quality,
							Qualities:       item.Qualities,
							AudioType:       "original",
							AudioLabel:      "Оригинал JP",
							Language:        "jp",
							SubtitleMode:    item.SubtitleMode,
							Referer:         jutsuTVOrigin + "/",
							Codec:           "HLS",
							ExactMatch:      true,
							IsOriginalAudio: true,
							HasSubtitles:    item.SubtitleMode != "none",
							HasRussianDub:   false,
							ProxyRequired:   true,
						},
					})
				}
				return out
			},
		})
	}

	perProvider := make([][]RankedVideoCandidate, len(runs))
	statuses := make([]catalog.ProviderStatus, len(runs))
	fanoutCtx, cancelFanout := context.WithCancel(ctx)
	defer cancelFanout()
	isYummyProv := func(name string) bool {
		return name == "ru_yummyanime" || name == "yummyanime_tv"
	}
	isPriorityProv := func(name string) bool {
		switch name {
		case "ru_yummyanime", "yummyanime_tv", "anisubtv", "nyaa_torrserve":
			return true
		default:
			return false
		}
	}

	var (
		progMu         sync.Mutex
		yummyRemaining int
		yummyFound     bool
		otherReady     bool
		priorityCount  int
		graceOnce      sync.Once
		graceTimer     *time.Timer
	)
	for _, run := range runs {
		if isYummyProv(run.name) {
			yummyRemaining++
		}
	}
	triggerEarlyGrace := func() {
		graceOnce.Do(func() {
			progMu.Lock()
			graceTimer = time.AfterFunc(1200*time.Millisecond, cancelFanout)
			progMu.Unlock()
		})
	}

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
			pctx, cancel := context.WithTimeout(fanoutCtx, timeout)
			defer cancel()
			list := pr.fn(pctx)
			perProvider[idx] = list
			statuses[idx] = catalog.ProviderStatus{
				Provider:  pr.name,
				OK:        true,
				LatencyMs: time.Since(started).Milliseconds(),
				Count:     len(list),
			}
			hasClean := false
			for _, cand := range list {
				if cand.Source.SubtitleMode == "none" && !cand.Source.HasSubtitles {
					hasClean = true
					break
				}
			}
			progMu.Lock()
			if isYummyProv(pr.name) {
				yummyRemaining--
				if len(list) > 0 {
					yummyFound = true
				}
			}
			if len(list) > 0 {
				if hasClean {
					otherReady = true
				}
				if isPriorityProv(pr.name) {
					priorityCount += len(list)
					if priorityCount >= 2 {
						otherReady = true
					}
				}
			}
			shouldGrace := yummyFound || (yummyRemaining == 0 && otherReady)
			progMu.Unlock()
			if shouldGrace {
				triggerEarlyGrace()
			}
		}(i, run)
	}
	wg.Wait()
	progMu.Lock()
	if graceTimer != nil {
		graceTimer.Stop()
	}
	progMu.Unlock()

	var all []RankedVideoCandidate
	for _, list := range perProvider {
		all = append(all, list...)
	}
	return DedupeAndSortVideoSources(all), statuses, nil
}

func yummyListToCandidates(providerKey, domainTag string, list []YummyKodikEpisodeResult) []RankedVideoCandidate {
	out := make([]RankedVideoCandidate, 0, len(list))
	for _, item := range list {
		playerTag := item.PlayerTag
		if playerTag == "" {
			playerTag = "Kodik"
		}
		streamType := item.StreamType
		if streamType == "" {
			streamType = "hls"
		}
		codec := item.Codec
		if codec == "" {
			codec = "HLS"
		}
		tag := "RU субтитры"
		sourceLabel := fmt.Sprintf("%s (%s · Оригинал + субт.)", domainTag, playerTag)
		if item.SubtitleMode == "none" {
			tag = "Без субтитров (Оригинал)"
			sourceLabel = fmt.Sprintf("%s (Оригинал, без субт.)", domainTag)
		}
		out = append(out, RankedVideoCandidate{
			Rank: item.TierRank,
			Source: catalog.OnlineVideoSource{
				ID:              item.ID,
				Title:           fmt.Sprintf("%s · Оригинал JP (%s %s) · %s · %s", tag, item.Quality, codec, domainTag, item.DubLabel),
				Provider:        providerKey,
				SourceSite:      domainTag,
				SourceLabel:     sourceLabel,
				StreamURL:       item.URL,
				StreamType:      streamType,
				Quality:         item.Quality,
				Qualities:       item.Qualities,
				AudioType:       "original",
				AudioLabel:      "Оригинал JP",
				Language:        "jp",
				SubtitleMode:    item.SubtitleMode,
				Referer:         "https://" + domainTag + "/",
				Codec:           codec,
				ExactMatch:      true,
				IsOriginalAudio: true,
				HasSubtitles:    item.SubtitleMode != "none",
				ProxyRequired:   true,
			},
		})
	}
	return out
}
