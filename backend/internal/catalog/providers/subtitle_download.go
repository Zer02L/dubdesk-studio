package providers

import (
	"bytes"
	"compress/gzip"
	"context"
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
	if assLines >= 20 {
		score += 18
	}
	if reAssNamedSpeaker.MatchString(text) {
		score += 16
	}
	return score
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
