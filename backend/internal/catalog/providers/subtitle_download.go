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
	"regexp"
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
	"www.subtitlecat.com",
	"subtitlecat.com",
	"api.subdl.com",
	"dl.subdl.com",
	"subdl.com",
	"raw.githubusercontent.com",
	"archive.org",
	"anisub.watchflix.tech",
	"watchflix.tech",
	"anisub.tv",
	"anilibria.top",
}

var (
	reArrowTimingLine = regexp.MustCompile(`\d{1,2}:\d{2}[.,]\d{1,3}\s*-->\s*`)
	reAssDialogueLine = regexp.MustCompile(`(?im)^dialogue\s*:`)
	reAssNamedSpeaker = regexp.MustCompile(`(?im)^dialogue\s*:[^,\n]*,[^,\n]*,[^,\n]*,[^,\n]*,([A-Za-zА-Яа-яЁё][A-Za-zА-Яа-яЁё0-9 _.-]{1,24}),`)
	reMicroDVDBracket = regexp.MustCompile(`\{\d+\}\{\d+\}`)
	reSubtitleAdLine  = regexp.MustCompile(`(?i)(?:sync(?:ed)?\s+and\s+corrections?|corrected\s+by|subtitles?\s+by|www\.|https?://|opensubtitles|yifysubtitles|subdl\.com|subscene\.com)`)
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

// DownloadOnlineSubtitle downloads an allowlisted HTTPS subtitle file, unzips gzip payloads,
// detects/normalizes charset via subtitles.DecodeBytes, and validates subtitle syntax.
func DownloadOnlineSubtitle(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	u, err := ValidateSubtitleURL(rawURL)
	if err != nil {
		return nil, err
	}
	if client == nil {
		client = http.DefaultClient
	}
	ua := "DubDeskStudio/2.0"
	if strings.Contains(strings.ToLower(u.Hostname()), "opensubtitles.org") {
		ua = "TemporaryUserAgent"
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
	// Many subtitle providers (SubDL, YIFY) serve a ZIP archive instead of a plain file.
	if len(raw) > 4 && raw[0] == 'P' && raw[1] == 'K' && raw[2] == 0x03 && raw[3] == 0x04 {
		unzipped, zerr := extractFirstSubtitleFromZip(raw)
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

// LooksLikeValidSubtitleText rejects HTML error pages and verifies subtitle timing markers.
func LooksLikeValidSubtitleText(text string) bool {
	if len(text) < 20 {
		return false
	}
	headLen := min(400, len(text))
	head := strings.ToLower(text[:headLen])
	if strings.Contains(head, "<!doctype html") || strings.Contains(head, "<html") || strings.Contains(head, "<head>") {
		return false
	}
	return reArrowTimingLine.MatchString(text) || reAssDialogueLine.MatchString(text) || reMicroDVDBracket.MatchString(text)
}

// extractFirstSubtitleFromZip picks the first plausible subtitle file from a
// ZIP archive, ignoring macOS metadata and readme files.
func extractFirstSubtitleFromZip(raw []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, fmt.Errorf("subtitle zip open: %w", err)
	}
	for _, f := range zr.File {
		name := strings.ToLower(f.Name)
		if strings.HasPrefix(name, "__macosx/") || !reSubtitleFileExt.MatchString(name) {
			continue
		}
		rc, oerr := f.Open()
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

func scoreDownloadedSubtitleQuality(text, expectedLang string) float64 {
	arrows := len(reArrowTimingLine.FindAllStringIndex(text, -1))
	assLines := len(reAssDialogueLine.FindAllStringIndex(text, -1))
	cueCount := max(arrows, assLines)
	if cueCount < 3 {
		return -1
	}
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

	score := min(80.0, float64(cueCount)*0.4)
	if cueCount >= 35 {
		score += 25
	}
	if cueCount >= 90 {
		score += 8
	}
	if assLines >= 20 {
		score += 18
	}
	if reAssNamedSpeaker.MatchString(text) {
		score += 16
	}
	// Credit reliable structure but penalize ad/sync banners from subtitle farms.
	if ads := len(reSubtitleAdLine.FindAllString(text, -1)); ads > 0 {
		score -= min(24, float64(ads)*2)
	}
	return min(100, max(0, score))
}

var (
	reSubEpExplicit = regexp.MustCompile(`(?i)(?:\bS\d{1,2}E(\d{1,4})\b|\bE(\d{1,4})\b|(?:\s-\s)(\d{1,4})(?:\s|\[|\(|$))`)
	reSubTimeStamp  = regexp.MustCompile(`(\d{1,2}):(\d{2}):(\d{2})[.,](\d{2,3})`)
	reSubCRGroup    = regexp.MustCompile(`(?i)crunchyroll|subsplease|erai[-\s]?raws|\bcr\b`)
)

// SubtitleTrackMatchesEpisode returns false when the candidate filename explicitly
// names a different episode number than requested.
func SubtitleTrackMatchesEpisode(filename string, episode int) bool {
	if episode <= 0 || strings.TrimSpace(filename) == "" {
		return true
	}
	matches := reSubEpExplicit.FindAllStringSubmatch(filename, -1)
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
}

// Track exposes the DTO for external tests and service callers.
func (r rankedSubTrack) Track() catalog.SubtitleTrack { return r.track }

// QualityScore exposes the pre-download ranking signal.
func (r rankedSubTrack) QualityScore() int { return r.qualityScore }
