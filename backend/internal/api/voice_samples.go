package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/casting"
	"github.com/dubdesk/dubdesk-studio/backend/internal/media"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
	"github.com/go-chi/chi/v5"
)

const (
	voiceSampleMinBytes       = 256
	voiceSampleTimeout        = 25 * time.Second
	voiceSampleProbeTimeout   = 6 * time.Second
	voiceSampleProbeOKTTL     = 10 * time.Minute
	voiceSampleProbeFailTTL   = 2 * time.Minute
	voiceSampleProbeMaxCached = 64
	subAttrMaxFileBytes       = 4 << 20
	subAttrMaxCached          = 64
)

type cachedSubAttribution struct {
	unattributed bool
}

type voiceSampleFlight struct {
	done chan struct{}
	err  error
}

type cachedAudioProbe struct {
	streams   []media.ProbeStream
	expiresAt time.Time
}

type voiceSampleSource struct {
	path        string
	fingerprint string
	audioIdx    int
	isHTTPS     bool
	isDASH      bool
	isHLS       bool
}

func (s *Server) handleCharacterVoiceSample(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	projectID := chi.URLParam(r, "id")
	charID := chi.URLParam(r, "charId")

	proj, err := s.deps.DB.ReadQ.GetProject(ctx, projectID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Проект не найден"})
		return
	}
	ch, err := s.deps.DB.ReadQ.GetCharacter(ctx, charID)
	if err != nil || ch.ProjectID != proj.ID {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Персонаж не найден"})
		return
	}

	if s.deps.MediaEnv == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "FFmpeg недоступен для нарезки примеров голоса"})
		return
	}
	env := s.deps.MediaEnv.Detect(ctx)
	if !env.Available || env.FFmpegPath == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "FFmpeg недоступен для нарезки примеров голоса"})
		return
	}

	cueRows, err := s.deps.DB.ReadQ.ListCuesByProject(ctx, proj.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	requestedCueID := strings.TrimSpace(r.URL.Query().Get("cueId"))
	if requestedCueID == "" {
		if _, legacyRoundRobin, workingName := s.detectSubtitleAttributionState(proj, cueRows); legacyRoundRobin {
			label := workingName
			if label == "" {
				label = "SRT"
			}
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{
				"error": "В субтитрах серии (" + label + ") нет имён персонажей — реплики распределены автоматически и не совпадают с голосами. Выберите субтитры с ролями (ASS) или назначьте реплику персонажу вручную на таймлайне.",
			})
			return
		}
	}
	castCues := make([]casting.Cue, len(cueRows))
	for i, c := range cueRows {
		castCues[i] = casting.Cue{
			ID:          c.ID,
			CharacterID: c.CharacterID.String,
			StartMs:     c.StartMs,
			EndMs:       c.EndMs,
			Text:        c.Text,
			Status:      c.Status,
		}
	}

	candidates := casting.SelectVoiceSampleCandidates(castCues, charID, casting.DefaultMaxVoiceSamples)
	if len(candidates) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "У персонажа нет реплик в этой серии"})
		return
	}

	sampleIdx := 0
	var chosen casting.VoiceSampleCandidate
	if requestedCueID != "" {
		found := false
		for i, c := range candidates {
			if c.CueID == requestedCueID {
				sampleIdx = i
				chosen = c
				found = true
				break
			}
		}
		if !found {
			filtered := make([]casting.Cue, 0, len(castCues))
			hasTarget := false
			for _, c := range castCues {
				if c.CharacterID == charID {
					if c.ID == requestedCueID && c.EndMs > c.StartMs {
						filtered = append(filtered, c)
						hasTarget = true
					}
					continue
				}
				filtered = append(filtered, c)
			}
			if !hasTarget {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "Указанная реплика персонажа не найдена"})
				return
			}
			single := casting.SelectVoiceSampleCandidates(filtered, charID, 1)
			if len(single) == 0 {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "Указанная реплика персонажа не найдена"})
				return
			}
			chosen = single[0]
			sampleIdx = 0
		}
	} else {
		if rawIdx := strings.TrimSpace(r.URL.Query().Get("index")); rawIdx != "" {
			if parsedIdx, perr := strconv.Atoi(rawIdx); perr == nil {
				n := len(candidates)
				sampleIdx = ((parsedIdx % n) + n) % n
			}
		}
		chosen = candidates[sampleIdx]
	}

	src, statusCode, msg := s.resolveVoiceSampleSource(ctx, proj, env.FFprobePath)
	if statusCode != 0 {
		writeJSON(w, statusCode, map[string]string{"error": msg})
		return
	}

	cacheKeyRaw := strings.Join([]string{
		src.fingerprint,
		strconv.Itoa(src.audioIdx),
		charID,
		chosen.CueID,
		strconv.FormatInt(chosen.ClipStartMs, 10),
		strconv.FormatInt(chosen.ClipDurMs, 10),
	}, "|")
	sum := sha256.Sum256([]byte(cacheKeyRaw))
	hashHex := hex.EncodeToString(sum[:])[:16]
	cacheRel := path.Join("media", "voice_samples", hashHex+".m4a")
	cacheFull, err := s.deps.ProjectFS.Resolve(proj.FolderName, cacheRel)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	cacheStatus := "hit"
	if info, serr := os.Stat(cacheFull); serr != nil || info.Size() < voiceSampleMinBytes {
		cacheStatus = "miss"
		if err := s.generateVoiceSampleCoalesced(ctx, cacheKeyRaw, cacheFull, env.FFmpegPath, src, chosen); err != nil {
			if errors.Is(err, context.Canceled) || ctx.Err() != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Запрос отменён"})
				return
			}
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Не удалось вырезать пример голоса: " + err.Error()})
			return
		}
	}

	f, err := os.Open(cacheFull) // #nosec G304 -- cacheFull resolved and contained via ProjectFS.Resolve
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	hdr := w.Header()
	hdr.Set("Content-Type", "audio/mp4")
	hdr.Set("Cache-Control", "private, max-age=3600")
	hdr.Set("Cross-Origin-Resource-Policy", "same-origin")
	hdr.Set("Accept-Ranges", "bytes")
	hdr.Set("X-Voice-Sample-Index", strconv.Itoa(sampleIdx))
	hdr.Set("X-Voice-Sample-Total", strconv.Itoa(len(candidates)))
	hdr.Set("X-Voice-Sample-Cue-Id", chosen.CueID)
	hdr.Set("X-Voice-Sample-Start-Ms", strconv.FormatInt(chosen.StartMs, 10))
	hdr.Set("X-Voice-Sample-Duration-Ms", strconv.FormatInt(chosen.ClipDurMs, 10))
	hdr.Set("X-Voice-Sample-Audio-Track", strconv.Itoa(src.audioIdx))
	hdr.Set("X-Voice-Sample-Cache", cacheStatus)

	http.ServeContent(w, r, hashHex+".m4a", st.ModTime(), f)
}

func (s *Server) resolveVoiceSampleSource(ctx context.Context, proj sqlc.Project, ffprobePath string) (voiceSampleSource, int, string) {
	srcFull, origAsset, onlineAsset, useOnline, err := s.resolveActiveVideoSource(ctx, proj)
	if err != nil {
		return voiceSampleSource{}, http.StatusNotFound, "Видео серии ещё не загружено"
	}

	mediaType := "anime"
	if ep, epErr := s.deps.DB.ReadQ.GetEpisodeByProject(ctx, proj.ID); epErr == nil && strings.TrimSpace(ep.MediaType) != "" {
		mediaType = ep.MediaType
	}

	if !useOnline {
		var probe media.ProbeResult
		_ = json.Unmarshal([]byte(origAsset.CodecInfoJson), &probe)
		audioIdx := media.SelectOriginalAudioStreamIndex(probe.AudioStreams, mediaType, int(origAsset.AudioTrackIndex))
		return voiceSampleSource{
			path:        srcFull,
			fingerprint: origAsset.ID + ":" + origAsset.RelPath + ":" + strconv.FormatInt(origAsset.CreatedAt, 10),
			audioIdx:    audioIdx,
		}, 0, ""
	}

	out := voiceSampleSource{
		path:        srcFull,
		fingerprint: onlineAsset.ID + ":" + onlineAsset.RelPath + ":" + strconv.FormatInt(onlineAsset.CreatedAt, 10),
		audioIdx:    0,
	}

	metaLower := strings.ToLower(onlineAsset.RelPath + " " + onlineAsset.CodecInfoJson + " " + srcFull)
	isMKV := strings.Contains(strings.ToLower(onlineAsset.RelPath), "/api/proxy/torrserve") ||
		strings.Contains(metaLower, ".mkv") ||
		strings.Contains(metaLower, `"kind":"mkv"`)

	if isMKV && ffprobePath != "" {
		streams := s.probeOnlineAudioStreams(ctx, ffprobePath, srcFull)
		if len(streams) > 0 {
			out.audioIdx = media.SelectOriginalAudioStreamIndex(streams, mediaType, 0)
		}
	}

	if strings.HasPrefix(strings.ToLower(srcFull), "https://") {
		if u, uerr := url.Parse(srcFull); uerr == nil {
			out.isHTTPS = true
			out.isDASH = isDASHManifest("", u.Path, u.Path)
			out.isHLS = isHLSPlaylist("", u.Path, u.Path)
		}
	}
	return out, 0, ""
}

func (s *Server) probeOnlineAudioStreams(ctx context.Context, ffprobePath, srcURL string) []media.ProbeStream {
	now := time.Now()
	s.audioProbeMu.Lock()
	if entry, ok := s.audioProbeCache[srcURL]; ok && now.Before(entry.expiresAt) {
		s.audioProbeMu.Unlock()
		return entry.streams
	}
	s.audioProbeMu.Unlock()

	probeCtx, cancel := context.WithTimeout(ctx, voiceSampleProbeTimeout)
	defer cancel()

	var streams []media.ProbeStream
	ttl := voiceSampleProbeFailTTL
	if res, err := media.Probe(probeCtx, ffprobePath, srcURL); err == nil && res != nil {
		streams = res.AudioStreams
		ttl = voiceSampleProbeOKTTL
	}

	s.audioProbeMu.Lock()
	if len(s.audioProbeCache) >= voiceSampleProbeMaxCached {
		clear(s.audioProbeCache)
	}
	s.audioProbeCache[srcURL] = cachedAudioProbe{
		streams:   streams,
		expiresAt: time.Now().Add(ttl),
	}
	s.audioProbeMu.Unlock()
	return streams
}

func (s *Server) generateVoiceSampleCoalesced(
	ctx context.Context,
	flightKey string,
	cacheFull string,
	ffmpegPath string,
	src voiceSampleSource,
	cand casting.VoiceSampleCandidate,
) error {
	for attempt := 0; attempt < 2; attempt++ {
		s.voiceSampleFlightMu.Lock()
		if existing, ok := s.voiceSampleFlights[flightKey]; ok {
			s.voiceSampleFlightMu.Unlock()
			select {
			case <-existing.done:
				if existing.err == nil {
					return nil
				}
				if errors.Is(existing.err, context.Canceled) && ctx.Err() == nil && attempt == 0 {
					continue
				}
				return existing.err
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		fl := &voiceSampleFlight{done: make(chan struct{})}
		s.voiceSampleFlights[flightKey] = fl
		s.voiceSampleFlightMu.Unlock()

		fl.err = s.runVoiceSampleExtraction(ctx, cacheFull, ffmpegPath, src, cand)
		close(fl.done)

		s.voiceSampleFlightMu.Lock()
		delete(s.voiceSampleFlights, flightKey)
		s.voiceSampleFlightMu.Unlock()
		return fl.err
	}
	return context.Canceled
}

func (s *Server) runVoiceSampleExtraction(
	ctx context.Context,
	cacheFull string,
	ffmpegPath string,
	src voiceSampleSource,
	cand casting.VoiceSampleCandidate,
) error {
	select {
	case s.voiceSampleSem <- struct{}{}:
		defer func() { <-s.voiceSampleSem }()
	case <-ctx.Done():
		return ctx.Err()
	}

	if info, err := os.Stat(cacheFull); err == nil && info.Size() >= voiceSampleMinBytes {
		return nil
	}

	extractCtx, cancel := context.WithTimeout(ctx, voiceSampleTimeout)
	defer cancel()

	req := media.VoiceSampleRequest{
		SourcePath:    src.path,
		OutputPath:    cacheFull,
		StartMs:       cand.ClipStartMs,
		DurationMs:    cand.ClipDurMs,
		AudioTrackIdx: src.audioIdx,
	}

	if src.isHTTPS {
		baseURL, closeProxy, err := s.startVoiceSampleLoopbackProxy(extractCtx)
		if err != nil {
			return err
		}
		defer closeProxy()

		qs := url.Values{}
		qs.Set("mode", "stream")
		if src.isDASH {
			qs.Set("track", "audio")
		}
		qs.Set("url", src.path)
		req.SourcePath = baseURL + "/api/proxy/media?" + qs.Encode()
		req.IsHLS = src.isDASH || src.isHLS
	}

	return media.ExtractVoiceSample(extractCtx, s.deps.Supervisor, ffmpegPath, req)
}

// startVoiceSampleLoopbackProxy exposes handleProxyMedia on an ephemeral loopback port so FFmpeg
// inherits per-host Referer, User-Agent, SSRF checks, and Range forwarding on every HLS/DASH segment.
func (s *Server) startVoiceSampleLoopbackProxy(ctx context.Context) (string, func(), error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/proxy/media", s.handleProxyMedia)
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = srv.Serve(ln)
	}()
	return "http://" + ln.Addr().String(), func() {
		_ = srv.Close()
		_ = ln.Close()
	}, nil
}

func (s *Server) clearVoiceSampleCache(folderName string) {
	if s.deps.ProjectFS == nil || folderName == "" {
		return
	}
	dir, err := s.deps.ProjectFS.Resolve(folderName, path.Join("media", "voice_samples"))
	if err != nil {
		return
	}
	_ = os.RemoveAll(dir)
}

func (s *Server) findNewestWorkingSubtitleFile(folderName string) (string, os.FileInfo) {
	if s.deps.ProjectFS == nil || folderName == "" {
		return "", nil
	}
	var newestPath string
	var newestInfo os.FileInfo
	for _, ext := range workingSubtitleExts {
		fullPath, err := s.deps.ProjectFS.Resolve(folderName, path.Join("subtitles", "working."+ext))
		if err != nil {
			continue
		}
		info, serr := os.Stat(fullPath)
		if serr != nil || info.IsDir() || info.Size() == 0 {
			continue
		}
		if newestInfo == nil || info.ModTime().After(newestInfo.ModTime()) {
			newestInfo = info
			newestPath = fullPath
		}
	}
	return newestPath, newestInfo
}

func (s *Server) detectSubtitleAttributionState(proj sqlc.Project, cueRows []sqlc.Cue) (unattributed bool, legacyRoundRobin bool, workingName string) {
	if len(cueRows) < 10 {
		return false, false, ""
	}
	assignedCues := 0
	assignedChars := make(map[string]struct{})
	for _, c := range cueRows {
		if c.CharacterID.Valid && strings.TrimSpace(c.CharacterID.String) != "" {
			assignedCues++
			assignedChars[c.CharacterID.String] = struct{}{}
		}
	}

	newestPath, newestInfo := s.findNewestWorkingSubtitleFile(proj.FolderName)

	if newestPath == "" || newestInfo == nil {
		return assignedCues == 0, false, ""
	}
	if newestInfo.Size() > subAttrMaxFileBytes {
		return assignedCues == 0, false, filepath.Base(newestPath)
	}

	cacheKey := newestPath + ":" + strconv.FormatInt(newestInfo.ModTime().UnixNano(), 10) + ":" + strconv.FormatInt(newestInfo.Size(), 10)
	s.subAttrMu.Lock()
	cached, ok := s.subAttrCache[cacheKey]
	s.subAttrMu.Unlock()

	if !ok {
		raw, rerr := os.ReadFile(newestPath) // #nosec G304 -- newestPath resolved and contained via ProjectFS.Resolve
		if rerr != nil {
			return assignedCues == 0, false, filepath.Base(newestPath)
		}
		parsed, perr := subtitles.Parse(raw, "auto")
		if perr != nil {
			return assignedCues == 0, false, filepath.Base(newestPath)
		}
		explicitSpeakers := 0
		for _, c := range parsed.Cues {
			if strings.TrimSpace(c.Speaker) != "" {
				explicitSpeakers++
			}
		}
		cached = cachedSubAttribution{
			unattributed: len(parsed.Cues) >= 10 && explicitSpeakers*100 < len(parsed.Cues)*15,
		}
		s.subAttrMu.Lock()
		if len(s.subAttrCache) >= subAttrMaxCached {
			clear(s.subAttrCache)
		}
		s.subAttrCache[cacheKey] = cached
		s.subAttrMu.Unlock()
	}

	if !cached.unattributed {
		return false, false, filepath.Base(newestPath)
	}
	legacyRoundRobin = assignedCues*100 >= len(cueRows)*70 && len(assignedChars) >= 4
	unattributed = assignedCues == 0 || legacyRoundRobin || assignedCues*100 < len(cueRows)*15
	return unattributed, legacyRoundRobin, filepath.Base(newestPath)
}
