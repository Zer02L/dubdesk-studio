package providers

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
)

var allowedSubtitleHosts = []string{
	"opensubtitles-v3.strem.io",
	"subs5.strem.io",
	"dl.opensubtitles.org",
	"opensubtitles.org",
	"dl.opensubtitles.com",
	"api.opensubtitles.com",
	"smotret-anime.co",
	"smotret-anime.com",
	"smotret-anime.ru",
	"anime-365.ru",
	"feed.animetosho.org",
	"animetosho.org",
	"storage.animetosho.org",
	"www.subtitlecat.com",
	"subtitlecat.com",
	"subf2m.co",
	"www.subf2m.co",
	"yifysubtitles.ch",
	"www.yifysubtitles.ch",
	"api.subdl.com",
	"dl.subdl.com",
	"subdl.com",
	"raw.githubusercontent.com",
	"anisub.watchflix.tech",
	"watchflix.tech",
	"anisub.tv",
	"anilibria.top",
	"interkh.com",
	"fbphdplay.top",
	"fbcdnplayer.com",
}

var (
	reArrowTimingLine   = regexp.MustCompile(`\d{1,2}:\d{2}[.,]\d{1,3}\s*-->\s*`)
	reAssDialogueLine   = regexp.MustCompile(`(?im)^dialogue\s*:`)
	reMicroDVDBracket   = regexp.MustCompile(`\{\d+\}\{\d+\}`)
	reSubtitleAdLine    = regexp.MustCompile(`(?i)(?:sync(?:ed)?\s+and\s+corrections?|corrected\s+by|subtitles?\s+by|www\.|https?://|opensubtitles|yifysubtitles|subdl\.com|subscene\.com)`)
	reSubtitleLoginWall = regexp.MustCompile(`(?i)(?:in order to continue\s+opensubtitles|opensubtitles\.org[\s\S]{0,120}(?:need to log in|download limit|vip account|quota exceeded))`)
)

// IsAllowedSubtitleHost validates HTTPS hosts allowed for online subtitle downloading.
func IsAllowedSubtitleHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return false
	}
	for _, allowed := range allowedSubtitleHosts {
		if h == allowed || strings.HasSuffix(h, "."+allowed) {
			return true
		}
	}
	return false
}

// ValidateSubtitleURL verifies HTTPS scheme and allowlisted subtitle domain.
func ValidateSubtitleURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || !strings.EqualFold(u.Scheme, "https") || !IsAllowedSubtitleHost(u.Hostname()) {
		return nil, errors.New("subtitle URL host not in HTTPS allowlist")
	}
	return u, nil
}

// DownloadOnlineSubtitle downloads an allowlisted HTTPS subtitle file, unzips gzip/ZIP payloads,
// detects/normalizes charset via subtitles.DecodeBytes, and validates subtitle syntax.
func DownloadOnlineSubtitle(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	return DownloadOnlineSubtitleForEpisode(ctx, client, rawURL, 0, 0)
}

// DownloadOnlineSubtitleForEpisode downloads an allowlisted HTTPS subtitle file and prefers the
// requested season/episode entry when the upstream returns a multi-episode ZIP archive.
func DownloadOnlineSubtitleForEpisode(ctx context.Context, client *http.Client, rawURL string, season, episode int) ([]byte, error) {
	u, err := ValidateSubtitleURL(rawURL)
	if err != nil {
		return nil, err
	}
	if client == nil {
		client = http.DefaultClient
	}
	hostLower := strings.ToLower(u.Hostname())
	ua := "DubDeskStudio/2.0"
	referer := ""
	switch {
	case strings.Contains(hostLower, "opensubtitles.org"):
		ua = "TemporaryUserAgent"
	case hostLower == "subf2m.co" || strings.HasSuffix(hostLower, ".subf2m.co"):
		ua = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36"
	case hostLower == "yifysubtitles.ch" || strings.HasSuffix(hostLower, ".yifysubtitles.ch"):
		ua = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36"
		referer = "https://yifysubtitles.ch/"
	}

	reqClient := *client
	reqClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many subtitle redirects")
		}
		_, verr := ValidateSubtitleURL(req.URL.String())
		return verr
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	req.Header.Set("Accept", "text/plain, application/x-subrip, text/vtt, application/gzip, */*")

	resp, err := reqClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("upstream subtitle HTTP %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 5<<20))
	if err != nil {
		return nil, err
	}
	if len(raw) < 10 {
		return nil, errors.New("subtitle response too small")
	}

	// Gzip decompression if upstream returns raw compressed bytes (magic 1F 8B)
	if len(raw) > 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		gz, gerr := gzip.NewReader(bytes.NewReader(raw))
		if gerr != nil {
			return nil, fmt.Errorf("gzip open: %w", gerr)
		}
		unzipped, rerr := io.ReadAll(io.LimitReader(gz, 5<<20))
		_ = gz.Close()
		if rerr != nil {
			return nil, fmt.Errorf("gzip read: %w", rerr)
		}
		raw = unzipped
	}
	// Many subtitle providers (SubDL, Subf2m, YIFY) serve a ZIP archive instead of a plain file.
	if len(raw) > 4 && raw[0] == 'P' && raw[1] == 'K' && raw[2] == 0x03 && raw[3] == 0x04 {
		unzipped, zerr := extractSubtitleFromZip(raw, season, episode)
		if zerr != nil {
			return nil, zerr
		}
		raw = unzipped
	}

	decoded, _, derr := subtitles.DecodeBytes(raw, "auto")
	if derr != nil {
		decoded = string(raw)
	}
	if !LooksLikeValidSubtitleText(decoded) {
		return nil, errors.New("downloaded payload does not look like valid ASS/SRT/VTT subtitles")
	}
	return []byte(decoded), nil
}

// LooksLikeValidSubtitleText rejects HTML error pages and login-wall stubs, verifying subtitle timing markers.
func LooksLikeValidSubtitleText(text string) bool {
	if len(text) < 20 {
		return false
	}
	headLen := min(400, len(text))
	head := strings.ToLower(text[:headLen])
	if strings.Contains(head, "<!doctype html") || strings.Contains(head, "<html") || strings.Contains(head, "<head>") {
		return false
	}
	if len(text) < 2048 && reSubtitleLoginWall.MatchString(text) {
		return false
	}
	return reArrowTimingLine.MatchString(text) || reAssDialogueLine.MatchString(text) || reMicroDVDBracket.MatchString(text)
}

func hasExplicitZipEpisodeMatch(baseName string, season, episode int) bool {
	if episode <= 0 {
		return false
	}
	cleaned := reTechTokens.ReplaceAllString(reYearTag.ReplaceAllString(reHashTag.ReplaceAllString(strings.TrimSpace(baseName), " "), " "), " ")
	if seMatches := reSubSEExplicit.FindAllStringSubmatch(cleaned, -1); len(seMatches) > 0 {
		for _, m := range seMatches {
			var sStr, eStr string
			if m[1] != "" {
				sStr, eStr = m[1], m[2]
			} else {
				sStr, eStr = m[3], m[4]
			}
			var sNum, epNum int
			_, _ = fmt.Sscanf(sStr, "%d", &sNum)
			_, _ = fmt.Sscanf(eStr, "%d", &epNum)
			if epNum == episode && (season <= 0 || sNum == season) {
				return true
			}
		}
		return false
	}
	for _, m := range reSubEpExplicit.FindAllStringSubmatch(cleaned, -1) {
		for _, grp := range m[1:] {
			if grp == "" {
				continue
			}
			var epNum int
			if _, err := fmt.Sscanf(grp, "%d", &epNum); err == nil && epNum == episode {
				return SubtitleTrackMatchesSeasonEpisode(baseName, season, episode)
			}
		}
	}
	return false
}

// extractSubtitleFromZip picks the best matching subtitle file from a ZIP archive,
// ignoring macOS metadata and preferring the requested episode and ASS/SSA format.
func extractSubtitleFromZip(raw []byte, season, episode int) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, fmt.Errorf("subtitle zip open: %w", err)
	}
	type scoredZipFile struct {
		file     *zip.File
		mismatch bool
		score    int
	}
	candidates := make([]scoredZipFile, 0, len(zr.File))
	for _, f := range zr.File {
		slashName := strings.ReplaceAll(f.Name, "\\", "/")
		lowerName := strings.ToLower(slashName)
		if strings.HasPrefix(lowerName, "__macosx/") || !reSubtitleFileExt.MatchString(lowerName) {
			continue
		}
		baseName := path.Base(slashName)
		score := 0
		if strings.HasSuffix(lowerName, ".ass") || strings.HasSuffix(lowerName, ".ssa") {
			score += 20
		}
		mismatch := false
		if episode > 0 {
			if !SubtitleTrackMatchesSeasonEpisode(baseName, season, episode) {
				mismatch = true
			} else if hasExplicitZipEpisodeMatch(baseName, season, episode) {
				score += 50
			}
		}
		candidates = append(candidates, scoredZipFile{
			file:     f,
			mismatch: mismatch,
			score:    score,
		})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].mismatch != candidates[j].mismatch {
			return !candidates[i].mismatch
		}
		return candidates[i].score > candidates[j].score
	})
	for _, cand := range candidates {
		rc, oerr := cand.file.Open()
		if oerr != nil {
			continue
		}
		out, rerr := io.ReadAll(io.LimitReader(rc, 5<<20))
		_ = rc.Close()
		if rerr == nil && len(out) >= 10 {
			return out, nil
		}
	}
	return nil, errors.New("subtitle zip contains no readable SRT/ASS/VTT file")
}

// SubtitleContentHash identifies identical subtitle payloads coming from
// different aggregators so auto-import does not import the same cues twice.
func SubtitleContentHash(raw []byte) string {
	sum := sha256.Sum256(bytes.TrimSpace(raw))
	return hex.EncodeToString(sum[:8])
}

// SubtitleCandidateScore delegates to the shared catalog ranking so the list
// endpoint and best-subtitle import use identical quality signals.
func SubtitleCandidateScore(tr catalog.SubtitleTrack) float64 {
	return catalog.SubtitleCandidateScore(tr)
}

func buildCastLookupSets(castNames []string) (exactKeys, phoneticKeys, tokenKeys map[string]struct{}) {
	if len(castNames) == 0 {
		return nil, nil, nil
	}
	exactKeys = make(map[string]struct{}, len(castNames)*2)
	phoneticKeys = make(map[string]struct{}, len(castNames)*2)
	tokenKeys = make(map[string]struct{}, len(castNames)*3)
	for _, raw := range castNames {
		if k := catalog.NormalizeCharNameKey(raw); k != "" {
			exactKeys[k] = struct{}{}
		}
		if pk := catalog.PhoneticCharKey(raw); len(pk) >= 3 {
			phoneticKeys[pk] = struct{}{}
		}
		for _, tok := range catalog.TokenizeTitle(raw) {
			if len([]rune(tok)) >= 3 {
				tokenKeys[tok] = struct{}{}
				if ptk := catalog.PhoneticCharKey(tok); len(ptk) >= 4 {
					phoneticKeys[ptk] = struct{}{}
				}
			}
		}
	}
	return exactKeys, phoneticKeys, tokenKeys
}

func speakerMatchesCastSets(cleanSp string, exactKeys, phoneticKeys, tokenKeys map[string]struct{}) bool {
	if len(exactKeys) == 0 {
		return false
	}
	if _, ok := exactKeys[catalog.NormalizeCharNameKey(cleanSp)]; ok {
		return true
	}
	if pk := catalog.PhoneticCharKey(cleanSp); len(pk) >= 3 {
		if _, ok := phoneticKeys[pk]; ok {
			return true
		}
	}
	for _, tok := range catalog.TokenizeTitle(cleanSp) {
		if len([]rune(tok)) < 3 {
			continue
		}
		if _, ok := tokenKeys[tok]; ok {
			return true
		}
		if ptk := catalog.PhoneticCharKey(tok); len(ptk) >= 4 {
			if _, ok := phoneticKeys[ptk]; ok {
				return true
			}
		}
	}
	return false
}

func scoreDownloadedSubtitleQualityWithCast(text, expectedLang string, castNames []string) float64 {
	return ScoreSubtitleQualityWithCast(text, expectedLang, castNames)
}

// ScoreSubtitleQualityWithCast evaluates whether a subtitle payload is a quality,
// speaker-attributed track (ASS/SRT/VTT with real character names). Tracks without
// character attribution or with only dubber nicknames return -1.
func ScoreSubtitleQualityWithCast(text, expectedLang string, castNames []string) float64 {
	if expectedLang == "ru" {
		cyrCount, latCount := 0, 0
		for _, r := range text {
			switch {
			case (r >= 'А' && r <= 'я') || r == 'Ё' || r == 'ё':
				cyrCount++
			case unicode.Is(unicode.Latin, r):
				latCount++
			}
		}
		if cyrCount < 40 || float64(cyrCount) < float64(latCount)*0.25 {
			return -1
		}
	}

	parsed, err := subtitles.Parse([]byte(text), "auto")
	if err != nil {
		return -1
	}
	cueCount := len(parsed.Cues)
	if cueCount < 3 {
		return -1
	}

	exactKeys, phoneticKeys, tokenKeys := buildCastLookupSets(castNames)
	nonDubberSpeakers := make(map[string]struct{})
	dubberSpeakers := make(map[string]struct{})
	attributedLines := 0
	dubberLines := 0
	matchedCast := 0

	for _, cue := range parsed.Cues {
		speaker := strings.TrimSpace(cue.Speaker)
		if speaker == "" {
			continue
		}
		cleanSp, _, isGeneric := subtitles.CleanSpeakerLabel(speaker)
		if cleanSp == "" {
			continue
		}
		isCastMatch := speakerMatchesCastSets(cleanSp, exactKeys, phoneticKeys, tokenKeys)
		if !isCastMatch && subtitles.IsKnownDubberNickname(cleanSp) {
			dubberSpeakers[strings.ToLower(cleanSp)] = struct{}{}
			dubberLines++
			continue
		}
		attributedLines++
		if isCastMatch {
			matchedCast++
		}
		if !isGeneric {
			nonDubberSpeakers[strings.ToLower(cleanSp)] = struct{}{}
		}
	}

	dubberCount := len(dubberSpeakers)
	hasRealChars := attributedLines >= 2 && (matchedCast >= 1 ||
		(len(nonDubberSpeakers) >= 2 && attributedLines*4 >= cueCount && (dubberCount < 2 || len(nonDubberSpeakers) > dubberCount)))
	if !hasRealChars {
		return -1
	}

	assLines := len(reAssDialogueLine.FindAllStringIndex(text, -1))
	score := min(52.0, float64(cueCount)*0.3)
	if cueCount >= 35 {
		score += 12
	}
	if cueCount >= 90 {
		score += 4
	}
	if assLines >= 20 {
		score += 8
	}
	if matchedCast >= 1 {
		score += 24
	} else {
		score += 16
	}
	if dubberCount >= 2 && matchedCast == 0 && dubberLines >= 3 {
		score -= 16
	}

	// Credit reliable structure but penalize ad/sync banners from subtitle farms.
	if ads := len(reSubtitleAdLine.FindAllString(text, -1)); ads > 0 {
		score -= min(24, float64(ads)*2)
	}
	return min(100, max(0, score))
}

var (
	reSubSEExplicit = regexp.MustCompile(`(?i)(?:\bS(\d{1,2})[._\-\s]*E(\d{1,4})\b|\b(\d{1,2})x(\d{1,4})\b)`)
	reSubEpExplicit = regexp.MustCompile(`(?i)(?:\bE(\d{1,4})\b|\bEp\.?\s*(\d{1,4})\b|\bEpisode\s*(\d{1,4})\b|(?:\s-\s)(\d{1,4})(?:\s|\[|\(|v\d|$)|серия\s*(\d{1,4})|\[(\d{1,3})\])`)
	reSubSeasonOnly = regexp.MustCompile(`(?i)(?:\bSeason\s*(\d{1,2})\b|\bS(\d{1,2})\b|(\d{1,2})\s*сезон)`)
	reSubTimeStamp  = regexp.MustCompile(`(\d{1,2}):(\d{2}):(\d{2})[.,](\d{2,3})`)
	reSubCRGroup    = regexp.MustCompile(`(?i)crunchyroll|subsplease|erai[-\s]?raws|\bcr\b`)
)

// SubtitleTrackMatchesEpisode returns false when the candidate filename explicitly
// names a different episode number than requested.
func SubtitleTrackMatchesEpisode(filename string, episode int) bool {
	return SubtitleTrackMatchesSeasonEpisode(filename, 0, episode)
}

// SubtitleTrackMatchesSeasonEpisode returns false when the candidate filename explicitly
// names a different season or episode number than requested.
func SubtitleTrackMatchesSeasonEpisode(filename string, season, episode int) bool {
	if episode <= 0 && season <= 0 {
		return true
	}
	cleaned := strings.TrimSpace(filename)
	if cleaned == "" {
		return true
	}
	cleaned = reHashTag.ReplaceAllString(cleaned, " ")
	cleaned = reYearTag.ReplaceAllString(cleaned, " ")
	cleaned = reTechTokens.ReplaceAllString(cleaned, " ")

	if seMatches := reSubSEExplicit.FindAllStringSubmatch(cleaned, -1); len(seMatches) > 0 {
		for _, m := range seMatches {
			var sStr, eStr string
			if m[1] != "" {
				sStr, eStr = m[1], m[2]
			} else {
				sStr, eStr = m[3], m[4]
			}
			var sNum, epNum int
			_, _ = fmt.Sscanf(sStr, "%d", &sNum)
			_, _ = fmt.Sscanf(eStr, "%d", &epNum)
			epOK := episode <= 0 || epNum == episode
			sOK := season <= 0 || sNum == season
			if epOK && sOK {
				return true
			}
		}
		return false
	}

	if season > 0 {
		for _, m := range reSubSeasonOnly.FindAllStringSubmatch(cleaned, -1) {
			for _, grp := range m[1:] {
				if grp == "" {
					continue
				}
				var sNum int
				if _, err := fmt.Sscanf(grp, "%d", &sNum); err == nil && sNum != season {
					return false
				}
			}
		}
	}

	if episode > 0 {
		matches := reSubEpExplicit.FindAllStringSubmatch(cleaned, -1)
		if len(matches) == 0 {
			return true
		}
		for _, m := range matches {
			for _, grp := range m[1:] {
				if grp == "" {
					continue
				}
				var epNum int
				if _, err := fmt.Sscanf(grp, "%d", &epNum); err == nil && epNum == episode {
					return true
				}
			}
		}
		return false
	}
	return true
}

// SubtitleTrackMatchesTitle rejects subtitle filenames containing unexpected sequel/spin-off words
// relative to targetTitles (e.g. "Horimiya - Piece" when searching for "Horimiya").
func SubtitleTrackMatchesTitle(filename string, targetTitles []string) bool {
	if len(targetTitles) == 0 || strings.TrimSpace(filename) == "" {
		return true
	}
	titlePart := ExtractReleaseTitlePortion(filename)
	if titlePart == "" {
		return true
	}
	hasAlpha := false
	for _, w := range strings.Fields(catalog.NormalizeTitle(titlePart)) {
		if len([]rune(w)) < 2 || reDigitsOnlyToken.MatchString(w) || reIMDbToken.MatchString(w) {
			continue
		}
		if _, stop := releaseTitleStopwords[w]; stop {
			continue
		}
		hasAlpha = true
		break
	}
	if !hasAlpha {
		return true
	}
	return !HasUnexpectedSequelWords(filename, targetTitles)
}

// estimateSubtitleMaxEndMs scans ASS/SRT/VTT timestamps to find the latest cue time in ms.
func estimateSubtitleMaxEndMs(text string) int64 {
	var maxMs int64
	for _, m := range reSubTimeStamp.FindAllStringSubmatch(text, -1) {
		var h, min, sec, frac int64
		_, _ = fmt.Sscanf(m[1], "%d", &h)
		_, _ = fmt.Sscanf(m[2], "%d", &min)
		_, _ = fmt.Sscanf(m[3], "%d", &sec)
		_, _ = fmt.Sscanf(m[4], "%d", &frac)
		if len(m[4]) == 2 {
			frac *= 10
		}
		ms := ((h*3600 + min*60 + sec) * 1000) + frac
		if ms > maxMs {
			maxMs = ms
		}
	}
	return maxMs
}

// SubtitleDurationMatches checks that downloaded subtitle timestamps fit the target video duration.
func SubtitleDurationMatches(text string, videoDurationMs int64) bool {
	if videoDurationMs <= 120_000 {
		return true
	}
	maxMs := estimateSubtitleMaxEndMs(text)
	if maxMs <= 0 {
		return true
	}
	if maxMs > videoDurationMs+90_000 {
		return false
	}
	if maxMs < int64(float64(videoDurationMs)*0.35) {
		return false
	}
	return true
}

func normalizeSubtitleLangInfo(raw string) (code, label string, priority int) {
	lower := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case lower == "ru" || lower == "rus" || strings.HasPrefix(lower, "ru-") || strings.Contains(lower, "russian"):
		return "ru", "Русский (RU)", 0
	case lower == "en" || lower == "eng" || strings.HasPrefix(lower, "en-") || strings.Contains(lower, "english"):
		return "en", "English (EN)", 1
	case lower == "uk" || lower == "ukr":
		return "uk", "Українська (UK)", 2
	case lower == "ja" || lower == "jpn":
		return "ja", "日本語 (JA)", 3
	default:
		if lower == "" {
			lower = "other"
		}
		return lower, strings.ToUpper(lower), 9
	}
}

type rankedSubTrack struct {
	track        catalog.SubtitleTrack
	priority     int
	qualityScore int
	exactIDMatch bool
}

// Track exposes the DTO for external tests and service callers.
func (r rankedSubTrack) Track() catalog.SubtitleTrack { return r.track }

// QualityScore exposes the pre-download ranking signal.
func (r rankedSubTrack) QualityScore() int { return r.qualityScore }
