package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/casting"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog/providers"
	"github.com/dubdesk/dubdesk-studio/backend/internal/media"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
)

func (s *Server) registerCatalogImportRoutes() {
	s.registerEpisodeCharactersRoute()
	type ImportRemoteSubIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			URL         string `json:"url" minLength:"1"`
			AsSecondary bool   `json:"as_secondary,omitempty"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "import-catalog-subtitles",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/catalog/import-subtitles",
		Summary:     "Download an online subtitle file from an allowlisted HTTPS source and import cues",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *ImportRemoteSubIn) (*struct{ Body ProjectSnapshotDTO }, error) {
		proj, err := s.deps.DB.ReadQ.GetProject(ctx, in.ProjectID)
		if err != nil {
			return nil, humaNotFound("project not found")
		}
		client := s.subtitleDownloadClient
		if client == nil {
			client = newSubtitleDownloadClient()
		}
		season, episode := 0, 0
		if ep, eerr := s.deps.DB.ReadQ.GetEpisodeByProject(ctx, proj.ID); eerr == nil {
			season = int(ep.Season)
			episode = int(ep.EpisodeNum)
		}
		raw, err := providers.DownloadOnlineSubtitleForEpisode(ctx, client, in.Body.URL, season, episode)
		if err != nil {
			return nil, humaBadRequest(err)
		}
		parsed, err := subtitles.Parse(raw, "auto")
		if err != nil {
			return nil, humaBadRequest(err)
		}
		if err := s.importParsedSubtitles(ctx, proj, parsed, raw, in.Body.AsSecondary); err != nil {
			return nil, humaInternal(err)
		}
		snap, err := s.loadProjectSnapshot(ctx, proj.ID)
		if err != nil {
			return nil, humaInternal(err)
		}
		return &struct{ Body ProjectSnapshotDTO }{Body: *snap}, nil
	})

	type ImportBestSubsIn struct {
		ProjectID string `path:"id"`
		Body      catalog.SubtitleQuery
	}
	type ImportBestSubsOut struct {
		Body struct {
			PrimaryLang       string             `json:"primary_lang,omitempty"`
			PrimaryFilename   string             `json:"primary_filename,omitempty"`
			SecondaryLang     string             `json:"secondary_lang,omitempty"`
			SecondaryFilename string             `json:"secondary_filename,omitempty"`
			Count             int                `json:"count"`
			Snapshot          ProjectSnapshotDTO `json:"snapshot"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "import-best-catalog-subtitles",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/catalog/import-best-subtitles",
		Summary:     "Auto-select and import best RU primary + EN secondary online subtitles",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *ImportBestSubsIn) (*ImportBestSubsOut, error) {
		if s.deps.Catalog == nil {
			return nil, humaBadRequest(errors.New("catalog disabled"))
		}
		proj, err := s.deps.DB.ReadQ.GetProject(ctx, in.ProjectID)
		if err != nil {
			return nil, humaNotFound("project not found")
		}

		if len(in.Body.CastNames) == 0 {
			if existingChars, cerr := s.deps.DB.ReadQ.ListCharactersByProject(ctx, proj.ID); cerr == nil {
				for _, ch := range existingChars {
					if strings.TrimSpace(ch.Name) != "" {
						in.Body.CastNames = append(in.Body.CastNames, ch.Name)
					}
					in.Body.CastNames = append(in.Body.CastNames, decodeAliasesJSON(ch.AliasesJson)...)
				}
			}
		}

		mkvRes := s.probeAndExtractMKVSubtitles(ctx, proj, &in.Body)
		mkvRUQuality := len(mkvRes.ruRaw) > 0 && providers.ScoreSubtitleQualityWithCast(string(mkvRes.ruRaw), "ru", in.Body.CastNames) >= 0
		mkvENQuality := len(mkvRes.enRaw) > 0 && providers.ScoreSubtitleQualityWithCast(string(mkvRes.enRaw), "en", in.Body.CastNames) >= 0

		if mkvRUQuality {
			parsedRU, perr := subtitles.Parse(mkvRes.ruRaw, "auto")
			if perr == nil && len(parsedRU.Cues) > 0 {
				if ierr := s.importParsedSubtitles(ctx, proj, parsedRU, mkvRes.ruRaw, false); ierr != nil {
					return nil, humaInternal(ierr)
				}
				secLang, secFile := "", ""
				if mkvENQuality {
					if parsedEN, serr := subtitles.Parse(mkvRes.enRaw, "auto"); serr == nil && len(parsedEN.Cues) > 0 {
						if ierr := s.importParsedSubtitles(ctx, proj, parsedEN, mkvRes.enRaw, true); ierr == nil {
							secLang = "en"
							secFile = "MKV встроенная (EN)"
						}
					}
				}
				snap, err := s.loadProjectSnapshot(ctx, proj.ID)
				if err != nil {
					return nil, humaInternal(err)
				}
				var out ImportBestSubsOut
				out.Body.PrimaryLang = "ru"
				out.Body.PrimaryFilename = "MKV встроенная (RU)"
				out.Body.SecondaryLang = secLang
				out.Body.SecondaryFilename = secFile
				out.Body.Count = len(parsedRU.Cues)
				out.Body.Snapshot = *snap
				return &out, nil
			}
		}

		best, err := s.deps.Catalog.FetchBestSubtitles(ctx, in.Body)
		if err != nil {
			if mkvENQuality {
				if parsedEN, perr := subtitles.Parse(mkvRes.enRaw, "auto"); perr == nil && len(parsedEN.Cues) > 0 {
					if ierr := s.importParsedSubtitles(ctx, proj, parsedEN, mkvRes.enRaw, false); ierr != nil {
						return nil, humaInternal(ierr)
					}
					snap, serr := s.loadProjectSnapshot(ctx, proj.ID)
					if serr != nil {
						return nil, humaInternal(serr)
					}
					var out ImportBestSubsOut
					out.Body.PrimaryLang = "en"
					out.Body.PrimaryFilename = "MKV встроенная (EN)"
					out.Body.Count = len(parsedEN.Cues)
					out.Body.Snapshot = *snap
					return &out, nil
				}
			}
			// Fallback to the ranked "team subtitles" list (same source as Субтитры команд -> Выбрать)
			// so episodes with SRT/VTT or non-ASS tracks still import and resolve characters via speaker_resolver.
			if teamTrack, teamRaw, teamParsed, terr := s.downloadTeamSubtitleFallback(ctx, in.Body); terr == nil {
				if ierr := s.importParsedSubtitles(ctx, proj, teamParsed, teamRaw, false); ierr != nil {
					return nil, humaInternal(ierr)
				}
				snap, serr := s.loadProjectSnapshot(ctx, proj.ID)
				if serr != nil {
					return nil, humaInternal(serr)
				}
				var out ImportBestSubsOut
				out.Body.PrimaryLang = teamTrack.Lang
				out.Body.PrimaryFilename = teamTrack.Filename
				out.Body.Count = len(teamParsed.Cues)
				out.Body.Snapshot = *snap
				return &out, nil
			}
			return nil, humaBadRequest(err)
		}

		parsedPrimary, err := subtitles.Parse(best.PrimaryRaw, "auto")
		if err != nil {
			return nil, humaBadRequest(err)
		}
		if err := s.importParsedSubtitles(ctx, proj, parsedPrimary, best.PrimaryRaw, false); err != nil {
			return nil, humaInternal(err)
		}
		secLang, secFile := "", ""
		if mkvENQuality && best.PrimaryLang == "ru" {
			if parsedEN, serr := subtitles.Parse(mkvRes.enRaw, "auto"); serr == nil && len(parsedEN.Cues) > 0 {
				if ierr := s.importParsedSubtitles(ctx, proj, parsedEN, mkvRes.enRaw, true); ierr == nil {
					secLang = "en"
					secFile = "MKV встроенная (EN)"
				}
			}
		} else if len(best.SecondaryRaw) > 0 {
			if parsedSec, serr := subtitles.Parse(best.SecondaryRaw, "auto"); serr == nil && len(parsedSec.Cues) > 0 {
				if ierr := s.importParsedSubtitles(ctx, proj, parsedSec, best.SecondaryRaw, true); ierr == nil {
					secLang = best.SecondaryLang
					if best.Secondary != nil {
						secFile = best.Secondary.Filename
					}
				}
			}
		}
		snap, err := s.loadProjectSnapshot(ctx, proj.ID)
		if err != nil {
			return nil, humaInternal(err)
		}
		var out ImportBestSubsOut
		out.Body.PrimaryLang = best.PrimaryLang
		if best.Primary != nil {
			out.Body.PrimaryFilename = best.Primary.Filename
		}
		out.Body.SecondaryLang = secLang
		out.Body.SecondaryFilename = secFile
		out.Body.Count = len(parsedPrimary.Cues)
		out.Body.Snapshot = *snap
		return &out, nil
	})
}

type mkvExtractedSubs struct {
	ruRaw []byte
	enRaw []byte
}

func (s *Server) probeAndExtractMKVSubtitles(ctx context.Context, proj sqlc.Project, q *catalog.SubtitleQuery) mkvExtractedSubs {
	var res mkvExtractedSubs
	srcFull, origAsset, onlineAsset, useOnline, err := s.resolveActiveVideoSource(ctx, proj)
	if err != nil {
		return res
	}
	if q.VideoDurationMs <= 0 {
		switch {
		case useOnline && onlineAsset.DurationMs > 0:
			q.VideoDurationMs = onlineAsset.DurationMs
		case !useOnline && origAsset.DurationMs > 0:
			q.VideoDurationMs = origAsset.DurationMs
		case proj.DurationMs > 0:
			q.VideoDurationMs = proj.DurationMs
		}
	}
	if q.VideoFilename == "" {
		if useOnline {
			q.VideoFilename = onlineAsset.RelPath + " " + onlineAsset.CodecInfoJson
		} else {
			q.VideoFilename = origAsset.RelPath
		}
	}
	if useOnline && q.Type != "movie" {
		if !providers.SubtitleTrackMatchesSeasonEpisode(onlineAsset.RelPath, q.Season, q.Episode) {
			return res
		}
		var targetTitles []string
		for _, t := range []string{q.TitleEn, q.Title, q.TitleRu} {
			if strings.TrimSpace(t) != "" {
				targetTitles = append(targetTitles, t)
			}
		}
		if !providers.SubtitleTrackMatchesTitle(onlineAsset.RelPath, targetTitles) {
			return res
		}
	}
	if s.deps.MediaEnv == nil {
		return res
	}
	env := s.deps.MediaEnv.Detect(ctx)
	if !env.Available || env.FFprobePath == "" || env.FFmpegPath == "" {
		return res
	}
	// Probe only local files or MKV/TorrServe streams (skip HLS .m3u8 playlists).
	lowerSrc := strings.ToLower(srcFull)
	if strings.Contains(lowerSrc, ".m3u8") {
		return res
	}

	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	probe, perr := media.Probe(probeCtx, env.FFprobePath, srcFull)
	if perr != nil {
		return res
	}
	if probe.DurationMs > 0 {
		q.VideoDurationMs = probe.DurationMs
	}
	if len(probe.SubtitleStreams) == 0 {
		return res
	}

	ruIdx, enIdx, fallbackIdx := -1, -1, -1
	for _, st := range probe.SubtitleStreams {
		codec := strings.ToLower(st.CodecName)
		if codec == "hdmv_pgs_subtitle" || codec == "dvd_subtitle" || codec == "pgssub" {
			continue
		}
		if fallbackIdx < 0 {
			fallbackIdx = st.Index
		}
		lang := strings.ToLower(strings.TrimSpace(st.Language))
		title := strings.ToLower(strings.TrimSpace(st.Title))
		switch {
		case ruIdx < 0 && (lang == "ru" || lang == "rus" || strings.Contains(title, "rus") || strings.Contains(title, "рус")):
			ruIdx = st.Index
		case enIdx < 0 && (lang == "en" || lang == "eng" || strings.Contains(title, "eng") || strings.Contains(title, "crunchyroll") || strings.Contains(title, "dialogue")):
			enIdx = st.Index
		}
	}
	if enIdx < 0 && fallbackIdx >= 0 && fallbackIdx != ruIdx {
		enIdx = fallbackIdx
	}

	extractToBytes := func(streamIdx int, name string) []byte {
		if streamIdx < 0 {
			return nil
		}
		dstFull, derr := s.deps.ProjectFS.Resolve(proj.FolderName, "subtitles/"+name)
		if derr != nil {
			return nil
		}
		exCtx, exCancel := context.WithTimeout(ctx, 10*time.Second)
		defer exCancel()
		if err := media.ExtractSubtitleTrack(exCtx, env.FFmpegPath, srcFull, streamIdx, dstFull); err != nil {
			return nil
		}
		raw, rerr := os.ReadFile(dstFull)
		if rerr != nil || len(raw) == 0 {
			return nil
		}
		return raw
	}

	var wg sync.WaitGroup
	if ruIdx >= 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res.ruRaw = extractToBytes(ruIdx, "extracted_ru.ass")
		}()
	}
	if enIdx >= 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res.enRaw = extractToBytes(enIdx, "extracted_en.ass")
		}()
	}
	wg.Wait()
	return res
}

type episodeCharactersRequest struct {
	Title       string                     `json:"title,omitempty"`
	TitleEn     string                     `json:"title_en,omitempty"`
	TitleRu     string                     `json:"title_ru,omitempty"`
	IMDbID      string                     `json:"imdb_id,omitempty"`
	Type        string                     `json:"type,omitempty"`
	MALID       int64                      `json:"mal_id,omitempty"`
	AniLibriaID int64                      `json:"anilibria_id,omitempty"`
	Season      int                        `json:"season,omitempty"`
	Episode     int                        `json:"episode,omitempty"`
	Cast        []catalog.CatalogCharacter `json:"cast,omitempty"`
}

type episodeCharactersResponse struct {
	Characters       []catalog.CatalogCharacter `json:"characters"`
	Source           string                     `json:"source"` // "subtitles-episode" | "catalog-fallback"
	SubtitleFilename string                     `json:"subtitle_filename,omitempty"`
	SubtitleLang     string                     `json:"subtitle_lang,omitempty"`
}

func (s *Server) registerEpisodeCharactersRoute() {
	type EpisodeCharsIn struct {
		Body episodeCharactersRequest
	}
	type EpisodeCharsOut struct {
		Body episodeCharactersResponse
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "parse-catalog-episode-characters",
		Method:      http.MethodPost,
		Path:        "/api/catalog/episode-characters",
		Summary:     "Parse character cast for a specific episode from online subtitles",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *EpisodeCharsIn) (*EpisodeCharsOut, error) {
		fallback := in.Body.Cast
		if fallback == nil {
			fallback = []catalog.CatalogCharacter{}
		}
		if s.deps.Catalog == nil {
			return &EpisodeCharsOut{Body: episodeCharactersResponse{
				Characters: fallback,
				Source:     "catalog-fallback",
			}}, nil
		}

		subQ := catalog.SubtitleQuery{
			Title:       in.Body.Title,
			TitleEn:     in.Body.TitleEn,
			TitleRu:     in.Body.TitleRu,
			IMDbID:      in.Body.IMDbID,
			Type:        in.Body.Type,
			MALID:       in.Body.MALID,
			AniLibriaID: in.Body.AniLibriaID,
			Season:      in.Body.Season,
			Episode:     in.Body.Episode,
		}
		for _, ch := range fallback {
			if strings.TrimSpace(ch.Name) != "" {
				subQ.CastNames = append(subQ.CastNames, ch.Name)
			}
			subQ.CastNames = append(subQ.CastNames, ch.Aliases...)
		}

		best, err := s.deps.Catalog.FetchBestSubtitles(ctx, subQ)
		if err == nil && best != nil {
			primaryName := ""
			if best.Primary != nil {
				primaryName = best.Primary.Filename
			}
			secondaryName := ""
			if best.Secondary != nil {
				secondaryName = best.Secondary.Filename
			}
			bestCandidates := []struct {
				raw      []byte
				lang     string
				filename string
			}{
				{best.PrimaryRaw, best.PrimaryLang, primaryName},
				{best.SecondaryRaw, best.SecondaryLang, secondaryName},
			}
			for _, cand := range bestCandidates {
				if len(cand.raw) == 0 {
					continue
				}
				parsed, perr := subtitles.Parse(cand.raw, "auto")
				if perr != nil || len(parsed.Cues) == 0 {
					continue
				}
				chars := extractEpisodeCharactersFromSubtitles(parsed, fallback)
				if len(chars) > 0 {
					return &EpisodeCharsOut{Body: episodeCharactersResponse{
						Characters:       chars,
						Source:           "subtitles-episode",
						SubtitleFilename: cand.filename,
						SubtitleLang:     cand.lang,
					}}, nil
				}
			}
		}

		if teamTrack, _, teamParsed, terr := s.downloadTeamSubtitleFallback(ctx, subQ); terr == nil {
			if chars := extractEpisodeCharactersFromSubtitles(teamParsed, fallback); len(chars) > 0 {
				return &EpisodeCharsOut{Body: episodeCharactersResponse{
					Characters:       chars,
					Source:           "subtitles-episode",
					SubtitleFilename: teamTrack.Filename,
					SubtitleLang:     teamTrack.Lang,
				}}, nil
			}
		}

		return &EpisodeCharsOut{Body: episodeCharactersResponse{
			Characters: fallback,
			Source:     "catalog-fallback",
		}}, nil
	})
}

func countRealAttributedSpeakers(parsed subtitles.ParseResult) (attributedCues int, distinctSpeakers int) {
	seen := make(map[string]struct{})
	for _, c := range parsed.Cues {
		sp := strings.TrimSpace(c.Speaker)
		if sp == "" || subtitles.IsNonSpeechSpeaker(sp) || subtitles.IsKnownDubberNickname(sp) {
			continue
		}
		cleanSp, _, _ := subtitles.CleanSpeakerLabel(sp)
		key := strings.ToLower(strings.TrimSpace(cleanSp))
		if key == "" {
			key = strings.ToLower(sp)
		}
		attributedCues++
		seen[key] = struct{}{}
	}
	return attributedCues, len(seen)
}

func isASSLikeSubtitleTrack(tr catalog.SubtitleTrack) bool {
	fmtLower := strings.ToLower(strings.TrimSpace(tr.Format))
	if fmtLower == "ass" || fmtLower == "ssa" {
		return true
	}
	nameLower := strings.ToLower(tr.Filename + " " + tr.URL)
	return strings.Contains(nameLower, ".ass") || strings.Contains(nameLower, ".ssa")
}

func (s *Server) downloadTeamSubtitleFallback(ctx context.Context, q catalog.SubtitleQuery) (catalog.SubtitleTrack, []byte, subtitles.ParseResult, error) {
	if s.deps.Catalog == nil {
		return catalog.SubtitleTrack{}, nil, subtitles.ParseResult{}, errors.New("catalog disabled")
	}
	subsResp := s.deps.Catalog.Subtitles(ctx, q)
	if len(subsResp.Tracks) == 0 {
		return catalog.SubtitleTrack{}, nil, subtitles.ParseResult{}, errors.New("no team subtitle tracks found")
	}

	ordered := make([]catalog.SubtitleTrack, len(subsResp.Tracks))
	copy(ordered, subsResp.Tracks)
	sort.SliceStable(ordered, func(i, j int) bool {
		ai := isASSLikeSubtitleTrack(ordered[i])
		aj := isASSLikeSubtitleTrack(ordered[j])
		if ai != aj {
			return ai
		}
		return false
	})

	client := s.subtitleDownloadClient
	if client == nil {
		client = newSubtitleDownloadClient()
	}

	type fallbackCandidate struct {
		track  catalog.SubtitleTrack
		raw    []byte
		parsed subtitles.ParseResult
		score  int
	}
	var bestAttributed *fallbackCandidate
	var firstUnattributed *fallbackCandidate

	tried := 0
	for _, tr := range ordered {
		if strings.TrimSpace(tr.URL) == "" {
			continue
		}
		if tried >= 8 {
			break
		}
		tried++
		dlCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		raw, err := providers.DownloadOnlineSubtitleForEpisode(dlCtx, client, tr.URL, q.Season, q.Episode)
		cancel()
		if err != nil || len(raw) == 0 {
			continue
		}
		parsed, err := subtitles.Parse(raw, "auto")
		if err != nil || len(parsed.Cues) == 0 {
			continue
		}
		attrCues, distinct := countRealAttributedSpeakers(parsed)
		isAttributed := attrCues >= 2 && attrCues*4 >= len(parsed.Cues) && distinct >= 2
		if isAttributed {
			if strings.EqualFold(tr.Lang, "ru") {
				return tr, raw, parsed, nil
			}
			score := attrCues + distinct*10
			if bestAttributed == nil || score > bestAttributed.score {
				bestAttributed = &fallbackCandidate{track: tr, raw: raw, parsed: parsed, score: score}
			}
			continue
		}
		if firstUnattributed == nil {
			firstUnattributed = &fallbackCandidate{track: tr, raw: raw, parsed: parsed}
		}
	}
	if bestAttributed != nil {
		return bestAttributed.track, bestAttributed.raw, bestAttributed.parsed, nil
	}
	if firstUnattributed != nil {
		return firstUnattributed.track, firstUnattributed.raw, firstUnattributed.parsed, nil
	}
	return catalog.SubtitleTrack{}, nil, subtitles.ParseResult{}, errors.New("failed to download team subtitle tracks")
}

func extractEpisodeCharactersFromSubtitles(parsed subtitles.ParseResult, catalogCast []catalog.CatalogCharacter) []catalog.CatalogCharacter {
	type speakerGroup struct {
		raw        string
		clean      string
		genderHint string
		isGeneric  bool
		cues       []casting.Cue
	}

	groups := make(map[string]*speakerGroup)
	for _, c := range parsed.Cues {
		if strings.TrimSpace(c.Speaker) == "" {
			continue
		}
		cleanSp, genderHint, isGeneric := subtitles.CleanSpeakerLabel(c.Speaker)
		name := cleanSp
		if name == "" {
			name = strings.TrimSpace(c.Speaker)
		}
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		g, ok := groups[key]
		if !ok {
			g = &speakerGroup{
				raw:        strings.TrimSpace(c.Speaker),
				clean:      name,
				genderHint: genderHint,
				isGeneric:  isGeneric,
			}
			groups[key] = g
		}
		if g.genderHint == "" && genderHint != "" {
			g.genderHint = genderHint
		}
		g.cues = append(g.cues, casting.Cue{
			StartMs: c.StartMs,
			EndMs:   c.EndMs,
			Text:    c.Text,
		})
	}
	if len(groups) == 0 {
		return nil
	}

	ordered := make([]*speakerGroup, 0, len(groups))
	hasNamed := false
	for _, g := range groups {
		if !g.isGeneric && !subtitles.IsKnownDubberNickname(g.clean) {
			hasNamed = true
		}
		ordered = append(ordered, g)
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		if len(ordered[i].cues) != len(ordered[j].cues) {
			return len(ordered[i].cues) > len(ordered[j].cues)
		}
		return ordered[i].clean < ordered[j].clean
	})

	matcher := newCharNameMatcher(len(catalogCast))
	tempChars := make([]sqlc.Character, len(catalogCast))
	castByID := make(map[string]catalog.CatalogCharacter, len(catalogCast))
	for i, ch := range catalogCast {
		cid := ch.ID
		if cid == "" {
			cid = "cat-" + strconv.Itoa(i+1)
		}
		aliasesRaw, _ := json.Marshal(ch.Aliases)
		tempChars[i] = sqlc.Character{
			ID:          cid,
			Name:        ch.Name,
			AliasesJson: string(aliasesRaw),
		}
		chCopy := ch
		chCopy.ID = cid
		castByID[cid] = chCopy
		matcher.register(&tempChars[i], ch.Aliases)
	}

	totalCues := len(parsed.Cues)
	seenMatchedID := make(map[string]int)
	out := make([]catalog.CatalogCharacter, 0, len(ordered))

	for _, g := range ordered {
		if hasNamed && subtitles.IsKnownDubberNickname(g.clean) {
			continue
		}
		hit := matcher.find(g.raw)
		if hit == nil && g.clean != g.raw {
			hit = matcher.find(g.clean)
		}
		if hit == nil {
			hit = resolveCompoundSpeaker(g.raw, matcher)
		}

		isMain := !g.isGeneric && (len(g.cues) >= 12 || (len(g.cues) >= 5 && len(g.cues)*12 >= totalCues))
		if hit != nil {
			if idx, dup := seenMatchedID[hit.ID]; dup {
				if isMain {
					out[idx].Role = "Main"
				}
				continue
			}
			base := castByID[hit.ID]
			if base.Gender == "" || base.Gender == "neutral" {
				inferred := casting.InferCharacterGender(casting.Character{Name: base.Name}, g.cues)
				if (inferred == "" || inferred == "neutral") && g.genderHint != "" {
					inferred = g.genderHint
				}
				if inferred != "" {
					base.Gender = inferred
				}
			}
			if isMain {
				base.Role = "Main"
			} else if base.Role == "" {
				base.Role = "Supporting"
			}
			seenMatchedID[hit.ID] = len(out)
			out = append(out, base)
			continue
		}

		if g.isGeneric {
			continue
		}

		role := "Supporting"
		if isMain {
			role = "Main"
		}
		gender := casting.InferCharacterGender(casting.Character{Name: g.clean}, g.cues)
		if (gender == "" || gender == "neutral") && g.genderHint != "" {
			gender = g.genderHint
		}
		out = append(out, catalog.CatalogCharacter{
			ID:     "sub-ep-" + strconv.Itoa(len(out)+1),
			Name:   g.clean,
			Role:   role,
			Gender: gender,
		})
	}

	return out
}
