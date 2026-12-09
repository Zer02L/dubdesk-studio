package providers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

var (
	reSeasonDetectA = regexp.MustCompile(`(?i)\bseason\s*(\d+)\b`)
	reSeasonDetectB = regexp.MustCompile(`(?i)\b(\d+)(?:nd|rd|th)\s+season\b`)
	reSeasonDetectC = regexp.MustCompile(`(?i)\b(\d+)\s*сезон\b`)
	reValidIMDbID   = regexp.MustCompile(`^tt\d{5,12}$`)
)

func detectSeasonFromSubtitleTitle(title string, fallback int) int {
	if fallback > 1 {
		return fallback
	}
	for _, re := range []*regexp.Regexp{reSeasonDetectA, reSeasonDetectB, reSeasonDetectC} {
		if m := re.FindStringSubmatch(title); len(m) > 1 {
			if n, err := strconv.Atoi(m[1]); err == nil && n >= 2 && n <= 20 {
				return n
			}
		}
	}
	return max(1, fallback)
}

// SubtitleDiscoveryService aggregates Anime365, AniSub.tv VTT, OpenSubtitles REST/v3, and SubtitleCat.
type SubtitleDiscoveryService struct {
	Client *http.Client
}

func NewSubtitleDiscoveryService(client *http.Client) *SubtitleDiscoveryService {
	return &SubtitleDiscoveryService{Client: client}
}

func (s *SubtitleDiscoveryService) SearchExtraSubtitles(ctx context.Context, q catalog.SubtitleQuery) ([]catalog.SubtitleTrack, []catalog.ProviderStatus) {
	title := strings.TrimSpace(q.TitleEn)
	if title == "" {
		title = strings.TrimSpace(q.Title)
	}
	titleRu := strings.TrimSpace(q.TitleRu)
	cleanTitle := strings.Join(strings.Fields(reTitleCleanPunct.ReplaceAllString(title, " ")), " ")
	isMovie := q.Type == "movie" || (q.Season <= 0 && q.Episode <= 0 && q.MALID == 0 && q.AniLibriaID == 0)
	season := 0
	episode := 0
	if !isMovie {
		season = detectSeasonFromSubtitleTitle(title+" "+titleRu, q.Season)
		episode = max(1, q.Episode)
	}
	hasValidIMDb := reValidIMDbID.MatchString(q.IMDbID)

	if !hasValidIMDb && cleanTitle == "" && titleRu == "" && q.MALID <= 0 {
		return nil, nil
	}

	var mu sync.Mutex
	var collected []rankedSubTrack
	seenURLs := make(map[string]struct{})
	seenFileKeys := make(map[string]struct{})
	var statuses []catalog.ProviderStatus

	pushTrack := func(rt rankedSubTrack) {
		if rt.track.URL == "" {
			return
		}
		if _, dup := seenURLs[rt.track.URL]; dup {
			return
		}
		seenURLs[rt.track.URL] = struct{}{}
		collected = append(collected, rt)
	}

	var wg sync.WaitGroup

	// 1. Anime365 (ASS by MAL ID)
	if q.MALID > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started := time.Now()
			epArg := episode
			if epArg <= 0 {
				epArg = 1
			}
			tracks, err := FetchAnime365Subtitles(ctx, s.Client, "", q.MALID, epArg)
			mu.Lock()
			for _, t := range tracks {
				pushTrack(t)
			}
			statuses = append(statuses, catalog.ProviderStatus{
				Provider:  "anime365",
				OK:        err == nil,
				LatencyMs: time.Since(started).Milliseconds(),
				Count:     len(tracks),
				Error:     errString(err),
			})
			mu.Unlock()
		}()
	}

	// 1b. SubDL (enabled with SUBDL_API_KEY; RU + EN by IMDb id or title)
	if apiKey := SubDLAPIKey(); apiKey != "" && (hasValidIMDb || cleanTitle != "") {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started := time.Now()
			tracks, err := FetchSubDLSubtitles(ctx, s.Client, apiKey, q.IMDbID, cleanTitle, season, episode, isMovie)
			mu.Lock()
			for _, t := range tracks {
				pushTrack(t)
			}
			statuses = append(statuses, catalog.ProviderStatus{
				Provider:  "subdl",
				OK:        err == nil,
				LatencyMs: time.Since(started).Milliseconds(),
				Count:     len(tracks),
				Error:     errString(err),
			})
			mu.Unlock()
		}()
	}

	// 1c. Internet Archive standalone subtitle files (keyless source)
	if cleanTitle != "" || titleRu != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started := time.Now()
			tracks := FetchInternetArchiveSubtitles(ctx, s.Client, cleanTitle, titleRu, season, episode, isMovie)
			mu.Lock()
			for _, t := range tracks {
				pushTrack(t)
			}
			statuses = append(statuses, catalog.ProviderStatus{
				Provider:  "archive_org_subtitles",
				OK:        true,
				LatencyMs: time.Since(started).Milliseconds(),
				Count:     len(tracks),
			})
			mu.Unlock()
		}()
	}

	// 1d. AnimeTosho standalone ASS/SRT attachments from fansub/WEB-DL releases
	isAnimeSubTarget := q.Type == "anime" || q.MALID > 0 || q.AniLibriaID > 0
	if isAnimeSubTarget && (cleanTitle != "" || titleRu != "") {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started := time.Now()
			tracks := FetchAnimeToshoSubtitles(ctx, s.Client, cleanTitle, titleRu, season, episode, isMovie)
			mu.Lock()
			for _, t := range tracks {
				pushTrack(t)
			}
			statuses = append(statuses, catalog.ProviderStatus{
				Provider:  "animetosho_subtitles",
				OK:        true,
				LatencyMs: time.Since(started).Milliseconds(),
				Count:     len(tracks),
			})
			mu.Unlock()
		}()
	}

	// 2. AniSub.tv VTT synced subtitles
	if isAnimeSubTarget && (cleanTitle != "" || titleRu != "") {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started := time.Now()
			searchTitle := cleanTitle
			if searchTitle == "" {
				searchTitle = titleRu
			}
			epArg := max(1, episode)
			sArg := max(1, season)
			res := SearchAnisubTvEpisode(ctx, s.Client, searchTitle, "", titleRu, "", sArg, epArg, true, isMovie)
			count := 0
			if res != nil && len(res.Subtitles) > 0 {
				epPad := fmt.Sprintf("%02d", epArg)
				mu.Lock()
				for _, sub := range res.Subtitles {
					code, label, prio := normalizeSubtitleLangInfo(sub.Lang)
					qScore := 40
					switch sub.Lang {
					case "ru":
						qScore = 96
					case "en":
						qScore = 86
					}
					pushTrack(rankedSubTrack{
						priority:     prio,
						qualityScore: qScore,
						track: catalog.SubtitleTrack{
							ID:        fmt.Sprintf("anisubtv-sub-%s-e%d-%s", res.Slug, epArg, sub.Lang),
							Lang:      code,
							LangLabel: label,
							URL:       sub.URL,
							Filename:  fmt.Sprintf("%s - E%s [AniSub.tv Sync] (%s).vtt", res.Title, epPad, strings.ToUpper(sub.Lang)),
							Source:    "AniSub.tv · VTT (Синхронно с видео)",
							Format:    "VTT",
						},
					})
					count++
				}
				mu.Unlock()
			}
			mu.Lock()
			statuses = append(statuses, catalog.ProviderStatus{
				Provider:  "anisubtv_subtitles",
				OK:        true,
				LatencyMs: time.Since(started).Milliseconds(),
				Count:     count,
			})
			mu.Unlock()
		}()
	}

	// 3. OpenSubtitles REST alphabetical query + Stremio v3
	if hasValidIMDb {
		imdbNum := strings.TrimLeft(strings.TrimPrefix(strings.ToLower(q.IMDbID), "tt"), "0")
		if imdbNum == "" {
			imdbNum = strings.TrimPrefix(strings.ToLower(q.IMDbID), "tt")
		}
		var exactEpRe *regexp.Regexp
		if !isMovie && episode > 0 {
			exactEpRe = regexp.MustCompile(fmt.Sprintf(`(?i)(?:s0?%d[._\-\s]*e0?%d(?:$|[^\d])|(?:^|[^a-z0-9])e0?%d(?:$|[^\d])|\b0?%d\b)`, season, episode, episode, episode))
		}

		runOSQuery := func(pathSuffix, expectedLang string) {
			cands := fetchOpenSubtitlesRest(ctx, s.Client, pathSuffix, expectedLang, cleanTitle, q.IMDbID, season, episode, exactEpRe, false)
			if len(cands) == 0 {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, cand := range cands {
				if _, dup := seenFileKeys[cand.fileKey]; dup {
					continue
				}
				seenFileKeys[cand.fileKey] = struct{}{}
				rt := cand.ranked
				rt.track.ID = fmt.Sprintf("osrest-%s-%d", cand.idSubtitleFile, len(collected))
				pushTrack(rt)
			}
		}

		ruPath := fmt.Sprintf("episode-%d/imdbid-%s/season-%d/sublanguageid-rus", episode, imdbNum, season)
		enPath := fmt.Sprintf("episode-%d/imdbid-%s/season-%d/sublanguageid-eng", episode, imdbNum, season)
		if isMovie {
			ruPath = fmt.Sprintf("imdbid-%s/sublanguageid-rus", imdbNum)
			enPath = fmt.Sprintf("imdbid-%s/sublanguageid-eng", imdbNum)
		}

		wg.Add(3)
		go func() {
			defer wg.Done()
			runOSQuery(ruPath, "ru")
		}()
		go func() {
			defer wg.Done()
			runOSQuery(enPath, "en")
		}()
		go func() {
			defer wg.Done()
			osV3 := NewOpenSubtitles("", "", s.Client)
			v3Tracks, _ := osV3.Subtitles(ctx, q)
			if len(v3Tracks) == 0 {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, tr := range v3Tracks {
				code, label, prio := normalizeSubtitleLangInfo(tr.Lang)
				tr.Lang = code
				tr.LangLabel = label
				qScore := 20
				if code == "ru" {
					qScore = 26
				}
				pushTrack(rankedSubTrack{
					priority:     prio,
					qualityScore: qScore,
					track:        tr,
				})
			}
		}()
	} else if cleanTitle != "" {
		// Title-based OpenSubtitles REST fallback for anime lacking an IMDb ID.
		var exactEpRe *regexp.Regexp
		if !isMovie && episode > 0 {
			exactEpRe = regexp.MustCompile(fmt.Sprintf(`(?i)(?:s0?%d[._\-\s]*e0?%d(?:$|[^\d])|(?:^|[^a-z0-9])e0?%d(?:$|[^\d])|\b0?%d\b)`, season, episode, episode, episode))
		}
		runOSTitleQuery := func(pathSuffix, expectedLang string) {
			cands := fetchOpenSubtitlesRest(ctx, s.Client, pathSuffix, expectedLang, cleanTitle, "", season, episode, exactEpRe, true)
			if len(cands) == 0 {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, cand := range cands {
				if _, dup := seenFileKeys[cand.fileKey]; dup {
					continue
				}
				seenFileKeys[cand.fileKey] = struct{}{}
				rt := cand.ranked
				rt.track.ID = fmt.Sprintf("osrest-%s-%d", cand.idSubtitleFile, len(collected))
				pushTrack(rt)
			}
		}
		escTitle := url.PathEscape(strings.ToLower(cleanTitle))
		ruPath := fmt.Sprintf("query-%s/sublanguageid-rus", escTitle)
		enPath := fmt.Sprintf("query-%s/sublanguageid-eng", escTitle)
		if !isMovie && episode > 0 {
			ruPath = fmt.Sprintf("episode-%d/query-%s/season-%d/sublanguageid-rus", episode, escTitle, season)
			enPath = fmt.Sprintf("episode-%d/query-%s/season-%d/sublanguageid-eng", episode, escTitle, season)
		}
		wg.Add(2)
		go func() {
			defer wg.Done()
			runOSTitleQuery(ruPath, "ru")
		}()
		go func() {
			defer wg.Done()
			runOSTitleQuery(enPath, "en")
		}()
	}

	wg.Wait()

	// Fallback: SubtitleCat if <2 RU or EN tracks found
	mu.Lock()
	ruCnt, enCnt := 0, 0
	for _, rt := range collected {
		switch rt.track.Lang {
		case "ru":
			ruCnt++
		case "en":
			enCnt++
		}
	}
	mu.Unlock()

	if (ruCnt < 2 || enCnt < 2) && cleanTitle != "" {
		shortTitle := cleanTitle
		if before, _, ok := strings.Cut(cleanTitle, ":"); ok {
			shortTitle = strings.TrimSpace(before)
		}
		for _, t := range FetchSubtitleCatFallback(ctx, s.Client, shortTitle, season, episode, isMovie) {
			mu.Lock()
			pushTrack(t)
			mu.Unlock()
		}
	}

	var targetTitles []string
	for _, t := range []string{cleanTitle, strings.TrimSpace(q.Title), strings.TrimSpace(q.TitleEn), titleRu} {
		if strings.TrimSpace(t) != "" {
			targetTitles = append(targetTitles, t)
		}
	}

	sort.SliceStable(collected, func(i, j int) bool {
		if collected[i].priority != collected[j].priority {
			return collected[i].priority < collected[j].priority
		}
		return collected[i].qualityScore > collected[j].qualityScore
	})

	var ruTracks, enTracks, otherTracks []catalog.SubtitleTrack
	for _, rt := range collected {
		if !isMovie && !SubtitleTrackMatchesSeasonEpisode(rt.track.Filename, season, episode) {
			continue
		}
		if !SubtitleTrackMatchesTitle(rt.track.Filename, targetTitles) {
			continue
		}
		switch rt.track.Lang {
		case "ru":
			if len(ruTracks) < 25 {
				ruTracks = append(ruTracks, rt.track)
			}
		case "en":
			if len(enTracks) < 15 {
				enTracks = append(enTracks, rt.track)
			}
		default:
			if len(otherTracks) < 4 {
				otherTracks = append(otherTracks, rt.track)
			}
		}
	}
	out := make([]catalog.SubtitleTrack, 0, len(ruTracks)+len(enTracks)+len(otherTracks))
	out = append(out, ruTracks...)
	out = append(out, enTracks...)
	out = append(out, otherTracks...)
	return out, statuses
}

func (s *SubtitleDiscoveryService) FetchBestSubtitles(ctx context.Context, q catalog.SubtitleQuery) (*catalog.BestSubtitlesResult, error) {
	tracks, _ := s.SearchExtraSubtitles(ctx, q)
	if len(tracks) == 0 {
		return nil, errors.New("no online subtitle tracks found")
	}

	isMovie := q.Type == "movie" || (q.Season <= 0 && q.Episode <= 0 && q.MALID == 0 && q.AniLibriaID == 0)
	season := 0
	episode := 0
	if !isMovie {
		titleHint := strings.TrimSpace(q.TitleEn)
		if titleHint == "" {
			titleHint = strings.TrimSpace(q.Title)
		}
		season = detectSeasonFromSubtitleTitle(titleHint+" "+q.TitleRu, q.Season)
		episode = max(1, q.Episode)
	}
	var targetTitles []string
	for _, t := range []string{q.TitleEn, q.Title, q.TitleRu} {
		if strings.TrimSpace(t) != "" {
			targetTitles = append(targetTitles, t)
		}
	}

	var ruCands, enCands, otherCands []catalog.SubtitleTrack
	for _, tr := range tracks {
		if !isMovie && !SubtitleTrackMatchesSeasonEpisode(tr.Filename, season, episode) {
			continue
		}
		if !SubtitleTrackMatchesTitle(tr.Filename, targetTitles) {
			continue
		}
		switch tr.Lang {
		case "ru":
			if len(ruCands) < 25 {
				ruCands = append(ruCands, tr)
			}
		case "en":
			if len(enCands) < 15 {
				enCands = append(enCands, tr)
			}
		default:
			if len(otherCands) < 4 {
				otherCands = append(otherCands, tr)
			}
		}
	}
	videoIsCR := reSubCRGroup.MatchString(q.VideoFilename)

	tryBest := func(list []catalog.SubtitleTrack, expectedLang string) (*catalog.SubtitleTrack, []byte) {
		var bestTrack *catalog.SubtitleTrack
		var bestRaw []byte
		bestScore := -1.0
		seenContent := make(map[string]struct{}, len(list))
		// Candidates arrive best-first; allow up to 20 HTTP attempts so upstream 404s
		// or unattributed tracks do not starve working tracks, while stopping after 5 valid payloads.
		maxAttempts := min(len(list), 20)
		validDownloaded := 0
		for _, tr := range list[:maxAttempts] {
			raw, err := DownloadOnlineSubtitle(ctx, s.Client, tr.URL)
			if err != nil {
				continue
			}
			validDownloaded++
			// Same cues re-uploaded to several aggregators should not win twice.
			hash := SubtitleContentHash(raw)
			if _, dup := seenContent[hash]; dup {
				continue
			}
			seenContent[hash] = struct{}{}
			contentScore := scoreDownloadedSubtitleQualityWithCast(string(raw), expectedLang, q.CastNames)
			if contentScore < 0 {
				continue
			}
			if !SubtitleDurationMatches(string(raw), q.VideoDurationMs) {
				continue
			}
			// Combine the downloaded text quality with source reputation: a short
			// dump from a subtitle farm must not outrank a clean ASS from a fansub.
			// Crunchyroll tracks always take priority when present.
			combined := 0.55*contentScore + 0.45*SubtitleCandidateScore(tr)
			lowerMeta := strings.ToLower(tr.Filename + " " + tr.Source)
			isExplicitCR := strings.Contains(lowerMeta, "crunchyroll")
			isCRGroup := isExplicitCR || reSubCRGroup.MatchString(tr.Filename) || reSubCRGroup.MatchString(tr.Source)
			if isExplicitCR {
				combined += 25
			} else if isCRGroup {
				combined += 15
			}
			if videoIsCR && isCRGroup {
				combined += 8
			}
			trCopy := tr
			if combined > bestScore {
				bestScore = combined
				bestTrack = &trCopy
				bestRaw = raw
			}
			if (isCRGroup && combined >= 95) || validDownloaded >= 5 {
				break
			}
		}
		return bestTrack, bestRaw
	}

	var ruTrack, enTrack *catalog.SubtitleTrack
	var ruRaw, enRaw []byte
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		ruTrack, ruRaw = tryBest(ruCands, "ru")
	}()
	go func() {
		defer wg.Done()
		enTrack, enRaw = tryBest(enCands, "en")
	}()
	wg.Wait()

	res := &catalog.BestSubtitlesResult{Candidates: tracks}
	if ruTrack != nil {
		res.Primary = ruTrack
		res.PrimaryRaw = ruRaw
		res.PrimaryLang = "ru"
		if enTrack != nil {
			res.Secondary = enTrack
			res.SecondaryRaw = enRaw
			res.SecondaryLang = "en"
		}
		return res, nil
	}
	if enTrack != nil {
		res.Primary = enTrack
		res.PrimaryRaw = enRaw
		res.PrimaryLang = "en"
		return res, nil
	}
	return nil, errors.New("no quality subtitles with character attribution found")
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
