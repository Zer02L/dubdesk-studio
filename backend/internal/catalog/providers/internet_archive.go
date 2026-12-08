package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

var (
	reIAYoutubeID = regexp.MustCompile(`(?i)^(?:youtube|yt|twitch)[-_]`)
	reIAMKV       = regexp.MustCompile(`(?i)\bmkv\b`)
	reIAHevc      = regexp.MustCompile(`(?i)x265|hevc|10bit|h265`)
)

type iaDoc struct {
	Identifier string `json:"identifier"`
	Title      string `json:"title"`
	Language   any    `json:"language"`
}

type iaFile struct {
	Name   string `json:"name"`
	Format string `json:"format"`
	Length string `json:"length"`
	Size   string `json:"size"`
	Width  string `json:"width"`
	Height string `json:"height"`
}

func iaFileQualityHeight(f iaFile) int {
	w, _ := strconv.Atoi(strings.TrimSpace(f.Width))
	h, _ := strconv.Atoi(strings.TrimSpace(f.Height))
	if eff := EffectiveResolutionHeight(w, h); eff > 0 {
		return eff
	}
	return ParseVideoQualityHeight(f.Name)
}

func flattenDocLang(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		var parts []string
		for _, item := range t {
			if s, ok := item.(string); ok {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, " ")
	default:
		return ""
	}
}

// SearchInternetArchiveEpisodes searches archive.org for clean RAW, softsub MKV, and MP4 anime/series/movie sources.
func SearchInternetArchiveEpisodes(ctx context.Context, client *http.Client, ffprobePath string, coreTerms []string, cleanJa string, season, episode int, isAnime, isMovie bool) []RankedVideoCandidate {
	if len(coreTerms) == 0 && len([]rune(cleanJa)) < 2 {
		return nil
	}
	var quoted []string
	for i := 0; i < len(coreTerms) && i < 3; i++ {
		quoted = append(quoted, fmt.Sprintf(`title:"%s"`, coreTerms[i]))
	}
	titleExpr := strings.Join(quoted, " OR ")
	padded := fmt.Sprintf("%02d", episode)
	noYT := "AND NOT identifier:youtube-* AND NOT identifier:twitch-*"

	var iaQueries []string
	if titleExpr != "" {
		if isMovie {
			iaQueries = append(iaQueries, fmt.Sprintf(`mediatype:movies %s AND (%s)`, noYT, titleExpr))
		} else {
			iaQueries = append(iaQueries, fmt.Sprintf(
				`mediatype:movies %s AND (%s) AND (title:"%s" OR title:"%d" OR title:"E%s" OR title:"S0%dE%s" OR title:"Episode %d")`,
				noYT, titleExpr, padded, episode, padded, season, padded, episode,
			))
			if isAnime {
				iaQueries = append(iaQueries, fmt.Sprintf(
					`mediatype:movies %s AND (%s) AND (raw OR raws OR "ohys-raws" OR "leopard-raws" OR "nc-raws" OR subsplease OR "erai-raws" OR toonshub OR judas OR ember OR asw OR bdrip OR "web-dl" OR mkv OR "no sub" OR "dual audio" OR 1080p)`,
					noYT, titleExpr,
				))
				iaQueries = append(iaQueries, fmt.Sprintf(
					`mediatype:movies %s AND (%s) AND ("rus sub" OR "ru sub" OR "рус суб" OR "eng sub" OR sub OR subbed OR language:jpn)`,
					noYT, titleExpr,
				))
			} else {
				iaQueries = append(iaQueries, fmt.Sprintf(`mediatype:movies %s AND (%s)`, noYT, titleExpr))
			}
		}
	}
	if isAnime && len([]rune(cleanJa)) >= 2 {
		iaQueries = append(iaQueries, fmt.Sprintf(`mediatype:movies %s AND (title:"%s" OR "%s")`, noYT, cleanJa, cleanJa))
	}

	var mu sync.Mutex
	docMap := make(map[string]iaDoc)
	var wg sync.WaitGroup
	for _, q := range iaQueries {
		wg.Add(1)
		go func(query string) {
			defer wg.Done()
			endpoint := fmt.Sprintf("https://archive.org/advancedsearch.php?q=%s&fl[]=identifier,title,language&sort[]=downloads+desc&rows=12&output=json", url.QueryEscape(query))
			var resp struct {
				Response struct {
					Docs []iaDoc `json:"docs"`
				} `json:"response"`
			}
			if err := doGetJSON(ctx, client, endpoint, nil, &resp); err != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, d := range resp.Response.Docs {
				if d.Identifier == "" {
					continue
				}
				if _, ok := docMap[d.Identifier]; !ok {
					docMap[d.Identifier] = d
				}
			}
		}(q)
	}
	wg.Wait()

	type rankedDoc struct {
		doc        iaDoc
		docEpScore int
		subTier    int
	}
	var filtered []rankedDoc
	for _, doc := range docMap {
		if reIAYoutubeID.MatchString(doc.Identifier) {
			continue
		}
		docTitle := doc.Title + " " + doc.Identifier
		if reNSFWBlock.MatchString(docTitle) || reNonEpClip.MatchString(docTitle) {
			continue
		}
		if HasWrongSeasonMarker(docTitle, season) {
			continue
		}
		isPack := reSoftsubGroup.MatchString(docTitle) || reIAMKV.MatchString(docTitle)
		if !isPack && reOtherLangSub.MatchString(docTitle) {
			continue
		}
		if !isPack && HasForeignDubMarker(docTitle) {
			continue
		}
		matchesJa := cleanJa != "" && strings.Contains(doc.Title, cleanJa)
		maxSim := 0.0
		if matchesJa {
			maxSim = 0.9
		} else {
			candTitle := doc.Title
			if candTitle == "" {
				candTitle = doc.Identifier
			}
			for _, t := range coreTerms {
				maxSim = max(maxSim, catalog.ComputeTitleSimilarity(t, candTitle))
			}
		}
		minSim := 0.35
		if isMovie {
			minSim = 0.55
		}
		if maxSim < minSim {
			continue
		}
		subPreview := ClassifyVideoSubtitles(nil, "", docTitle, isPack, false)
		docEpScore := ScoreEpisodeFilename(docTitle, episode)
		if isMovie {
			docEpScore = 85
		}
		filtered = append(filtered, rankedDoc{
			doc:        doc,
			docEpScore: docEpScore,
			subTier:    subPreview.TierRank,
		})
	}

	sort.Slice(filtered, func(i, j int) bool {
		aEx := filtered[i].docEpScore >= 70
		bEx := filtered[j].docEpScore >= 70
		if aEx != bEx {
			return aEx
		}
		if filtered[i].subTier != filtered[j].subTier {
			return filtered[i].subTier < filtered[j].subTier
		}
		return filtered[i].docEpScore > filtered[j].docEpScore
	})
	if len(filtered) > 10 {
		filtered = filtered[:10]
	}

	type docFiles struct {
		doc        iaDoc
		docEpScore int
		files      []iaFile
	}
	metas := make([]docFiles, len(filtered))
	var wgMeta sync.WaitGroup
	for i, rd := range filtered {
		wgMeta.Add(1)
		go func(idx int, item rankedDoc) {
			defer wgMeta.Done()
			var meta struct {
				Result json.RawMessage `json:"result"`
			}
			endpoint := fmt.Sprintf("https://archive.org/metadata/%s/files", url.PathEscape(item.doc.Identifier))
			if err := doGetJSON(ctx, client, endpoint, nil, &meta); err == nil {
				var files []iaFile
				_ = json.Unmarshal(meta.Result, &files)
				metas[idx] = docFiles{doc: item.doc, docEpScore: item.docEpScore, files: files}
			} else {
				metas[idx] = docFiles{doc: item.doc, docEpScore: item.docEpScore}
			}
		}(i, rd)
	}
	wgMeta.Wait()

	type fileCand struct {
		doc           iaDoc
		file          iaFile
		url           string
		isMkv         bool
		isCleanDeriv  bool
		preTierRank   int
		fileQualScore int
	}
	var cands []fileCand
	seenURLs := make(map[string]struct{})

	for _, mf := range metas {
		if len(mf.files) == 0 {
			continue
		}
		mkvStems := make(map[string]struct{})
		for _, f := range mf.files {
			lower := strings.ToLower(f.Name)
			if strings.HasSuffix(lower, ".mkv") {
				mkvStems[strings.TrimSuffix(lower, ".mkv")] = struct{}{}
			}
		}

		var playable []iaFile
		for _, f := range mf.files {
			lower := strings.ToLower(f.Name)
			isMkv := strings.HasSuffix(lower, ".mkv")
			if !strings.HasSuffix(lower, ".mp4") && !strings.HasSuffix(lower, ".webm") && !isMkv {
				continue
			}
			sz, _ := strconv.ParseInt(f.Size, 10, 64)
			if sz > 0 && sz < 3_000_000 {
				continue
			}
			if qH := iaFileQualityHeight(f); qH > 0 && qH < 460 {
				continue
			}
			if reNSFWBlock.MatchString(lower) || reNonEpClip.MatchString(lower) || HasWrongSeasonMarker(f.Name, season) {
				continue
			}
			if !isMkv && reOtherLangSub.MatchString(f.Name) {
				continue
			}
			if !isMkv && HasForeignDubMarker(f.Name) {
				continue
			}
			playable = append(playable, f)
		}
		if len(playable) == 0 {
			continue
		}

		var best *fileCand
		bestTier := 999999
		bestQual := -999999
		for _, f := range playable {
			lower := strings.ToLower(f.Name)
			isMkv := strings.HasSuffix(lower, ".mkv")
			stem := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(lower, ".mp4"), ".webm"), ".mkv")
			stem = strings.TrimSuffix(stem, ".ia")
			_, hasMkvSibling := mkvStems[stem]
			isCleanDeriv := !isMkv && (strings.HasSuffix(lower, ".ia.mp4") || strings.HasSuffix(lower, ".mp4")) && hasMkvSibling

			durF, _ := strconv.ParseFloat(f.Length, 64)
			sz, _ := strconv.ParseInt(f.Size, 10, 64)
			effScore := 0
			if isMovie {
				if durF >= 2400 || (durF == 0 && sz >= 150_000_000) {
					effScore = 85
				}
			} else {
				fileEpScore := ScoreEpisodeFilename(f.Name, episode)
				strippedLower := reHashTag.ReplaceAllString(lower, " ")
				strippedLower = reTechTokens.ReplaceAllString(strippedLower, " ")
				hasOtherEpNum := fileEpScore == 0 && reOtherEpGuess.MatchString(strippedLower)
				if fileEpScore >= 70 {
					effScore = fileEpScore
				} else if !hasOtherEpNum && mf.docEpScore >= 80 && len(playable) <= 4 && (durF == 0 || durF >= 600) {
					effScore = 75
				}
			}
			if effScore < 70 {
				continue
			}
			subCheck := ClassifyVideoSubtitles(nil, f.Name, mf.doc.Title, isMkv, isCleanDeriv)
			if !subCheck.Allowed {
				continue
			}
			containerBonus := 20
			switch {
			case isCleanDeriv:
				containerBonus = 28
			case isMkv:
				containerBonus = 14
			case strings.HasSuffix(lower, ".ia.mp4") || strings.EqualFold(f.Format, "h.264 ia"):
				containerBonus = 12
			}
			if reIAHevc.MatchString(lower) {
				containerBonus = -40
			}
			qH := iaFileQualityHeight(f)
			resBonus := 0
			effTier := subCheck.TierRank
			switch {
			case qH >= 1000:
				resBonus = 30
			case qH >= 700:
				resBonus = 20
			case qH > 0:
				resBonus = -25
				effTier += 150
			}
			qScore := effScore + containerBonus + resBonus
			if best == nil || effTier < bestTier || (effTier == bestTier && qScore > bestQual) {
				segs := strings.Split(f.Name, "/")
				for si, seg := range segs {
					segs[si] = url.PathEscape(seg)
				}
				streamURL := fmt.Sprintf("https://archive.org/download/%s/%s", url.PathEscape(mf.doc.Identifier), strings.Join(segs, "/"))
				bestTier = effTier
				bestQual = qScore
				best = &fileCand{
					doc:           mf.doc,
					file:          f,
					url:           streamURL,
					isMkv:         isMkv,
					isCleanDeriv:  isCleanDeriv,
					preTierRank:   effTier,
					fileQualScore: qScore,
				}
			}
		}
		if best != nil {
			if _, dup := seenURLs[best.url]; !dup {
				seenURLs[best.url] = struct{}{}
				cands = append(cands, *best)
			}
		}
	}

	sort.Slice(cands, func(i, j int) bool {
		if cands[i].preTierRank != cands[j].preTierRank {
			return cands[i].preTierRank < cands[j].preTierRank
		}
		return cands[i].fileQualScore > cands[j].fileQualScore
	})
	if len(cands) > 8 {
		cands = cands[:8]
	}

	probes := make([]*MediaProbeInfo, len(cands))
	if ffprobePath != "" {
		var wgProbe sync.WaitGroup
		for i, c := range cands {
			wgProbe.Add(1)
			go func(idx int, cand fileCand) {
				defer wgProbe.Done()
				probes[idx] = ProbeMediaStreams(ctx, ffprobePath, cand.url)
			}(i, c)
		}
		wgProbe.Wait()
	}

	var out []RankedVideoCandidate
	for i, c := range cands {
		probe := probes[i]
		if probe != nil && !probe.HasPlayableVideo {
			continue
		}
		if c.isMkv && (probe == nil || !probe.IsBrowserH264 || !probe.IsBrowserAudio) {
			continue
		}
		finalH := 0
		if probe != nil {
			finalH = EffectiveResolutionHeight(probe.Width, probe.Height)
		}
		if finalH == 0 {
			finalH = iaFileQualityHeight(c.file)
		}
		if finalH > 0 && finalH < 460 {
			continue
		}
		qualityLabel := NormalizeHeightToQualityLabel(finalH)
		if qualityLabel == "" {
			qualityLabel = "MP4"
		}
		subVerdict := ClassifyVideoSubtitles(probe, c.file.Name, c.doc.Title, c.isMkv, c.isCleanDeriv)
		if !subVerdict.Allowed {
			continue
		}
		audioBadge := "Оригинал"
		audioLang := "original"
		audioBonus := 0
		if isAnime {
			verdict := ClassifyAudioForAnime(probe, c.file.Name, c.doc.Title, flattenDocLang(c.doc.Language))
			if !verdict.Allowed {
				continue
			}
			audioBadge = verdict.Badge
			audioLang = verdict.AudioLang
			audioBonus = verdict.ScoreBonus
		}
		codecTag := "MP4"
		switch {
		case c.isMkv:
			codecTag = "H.264 MKV"
		case probe != nil && probe.IsBrowserH264:
			codecTag = "H.264"
		case probe != nil && len(probe.VideoCodecs) > 0:
			codecTag = strings.ToUpper(probe.VideoCodecs[0])
		}
		codecPenalty := 0
		if probe != nil && !probe.IsBrowserH264 {
			codecPenalty = 25
		}
		browserBonus := 0
		if probe != nil && probe.IsBrowserH264 {
			browserBonus = 2
		}
		rank := max(1, subVerdict.TierRank-audioBonus+codecPenalty-browserBonus)

		durSec := 0
		if df, err := strconv.ParseFloat(c.file.Length, 64); err == nil && df > 0 {
			durSec = int(math.Round(df))
		}
		sourceLabel := "archive.org (Internet Archive)"
		if c.isMkv {
			sourceLabel = "archive.org (Clean Softsub MKV)"
		}
		cleanName := strings.TrimSuffix(c.file.Name, regexp.MustCompile(`\.[^.]+$`).FindString(c.file.Name))
		out = append(out, RankedVideoCandidate{
			Rank: rank,
			Source: catalog.OnlineVideoSource{
				ID:              fmt.Sprintf("ia-%s-%s", c.doc.Identifier, c.file.Name),
				Title:           fmt.Sprintf("%s · %s (%s) · %s", subVerdict.LabelTag, audioBadge, codecTag, cleanName),
				Provider:        "internet_archive",
				SourceSite:      "archive.org",
				SourceLabel:     sourceLabel,
				StreamURL:       c.url,
				StreamType:      "mp4",
				Quality:         qualityLabel,
				AudioType:       audioLang,
				AudioLabel:      audioBadge,
				Language:        audioLang,
				SubtitleMode:    subVerdict.Mode,
				Codec:           codecTag,
				ExactMatch:      true,
				IsOriginalAudio: audioLang == "jp" || audioLang == "original",
				HasSubtitles:    subVerdict.Mode != "none",
				ProxyRequired:   false,
				DurationSec:     durSec,
			},
		})
	}
	return out
}
