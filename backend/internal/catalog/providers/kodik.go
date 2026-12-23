package providers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

var (
	reKodikOrigLabel   = regexp.MustCompile(`(?i)субтитр|subtitles?|оригинал|original|raw|японск|japanese|без\s*субтитр|без\s*озвучк|no\s*sub|сабы|фансаб|fansub`)
	reKodikSubTag      = regexp.MustCompile(`(?i)субтитр|sub|сабы|фансаб`)
	reKodikBezSub      = regexp.MustCompile(`(?i)(?:без\s*субтитр[а-яё]*|(?:no|without)\s*sub(?:titles?)?)`)
	reKodikBezOzvuchki = regexp.MustCompile(`(?i)без\s*озвучк[а-яё]*`)
	reKodikOrigVoice   = regexp.MustCompile(`(?i)(?:озвучк[а-яё]*\s+(?:оригинал[а-яё]*|original|японск[а-яё]*|japanese)|(?:оригинал[а-яё]*|original|японск[а-яё]*|japanese)\s+озвучк[а-яё]*)`)
	reKodikCleanOrig   = regexp.MustCompile(`(?i)оригинал|original|raw|без\s*субтитр|без\s*озвучк|японск|japanese|no\s*sub`)
	reKodikHttpPrefix  = regexp.MustCompile(`(?i)^(?:https?:)?//[a-z0-9.-]+/`)
	reKodikUrlParams   = regexp.MustCompile(`urlParams\s*=\s*'([^']+)'`)
	reKodikVInfoType   = regexp.MustCompile(`vInfo\.type\s*=\s*["']([^"']+)["']`)
	reKodikVarType     = regexp.MustCompile(`var\s+type\s*=\s*["']([^"']+)["']`)
	reKodikVInfoID     = regexp.MustCompile(`vInfo\.id\s*=\s*["']([^"']+)["']`)
	reKodikVarVideoID  = regexp.MustCompile(`var\s+videoId\s*=\s*["']([^"']+)["']`)
	reKodikVInfoHash   = regexp.MustCompile(`vInfo\.hash\s*=\s*["']([^"']+)["']`)
	reKodikAnirise     = regexp.MustCompile(`(?i)anirise|kazoku|medusa|sanae|sovetromantica`)
)

// IsAllowedKodikIframe validates that an iframe URL points to an allowed Kodik domain over HTTPS.
func IsAllowedKodikIframe(rawURL string) string {
	s := strings.TrimSpace(rawURL)
	if strings.HasPrefix(s, "//") {
		s = "https:" + s
	}
	u, err := url.Parse(s)
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "kodikplayer.com" || strings.HasSuffix(host, ".kodikplayer.com") ||
		host == "kodik.info" ||
		host == "aniqit.com" ||
		host == "kodik.cc" || strings.HasSuffix(host, ".kodik.cc") ||
		host == "kodik.biz" || strings.HasSuffix(host, ".kodik.biz") {
		return u.String()
	}
	return ""
}

func IsAllowedKodikTranslation(label string) bool {
	lower := strings.ToLower(label)
	if !reKodikOrigLabel.MatchString(lower) {
		return false
	}
	cleaned := reKodikBezOzvuchki.ReplaceAllString(lower, " ")
	cleaned = reKodikOrigVoice.ReplaceAllString(cleaned, " ")
	if HasForeignDubMarker(cleaned) && !reKodikSubTag.MatchString(lower) {
		return false
	}
	return true
}

func IsCleanOriginalKodikLabel(label string) bool {
	if !reKodikCleanOrig.MatchString(label) {
		return false
	}
	stripped := reKodikBezSub.ReplaceAllString(label, " ")
	return !reKodikSubTag.MatchString(stripped)
}

func RankKodikTranslation(label string) int {
	lower := strings.ToLower(label)
	if IsCleanOriginalKodikLabel(lower) {
		return 0
	}
	if strings.Contains(lower, "crunchyroll") {
		return 10
	}
	if reKodikAnirise.MatchString(lower) {
		return 20
	}
	return 30
}

// DecodeKodikLink decodes ROT-N + base64 obfuscated Kodik stream URLs.
func DecodeKodikLink(encodedSrc string) string {
	s := strings.TrimSpace(encodedSrc)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "https://") {
		return s
	}
	if strings.HasPrefix(s, "//") {
		return "https:" + s
	}

	for shift := 0; shift < 26; shift++ {
		var b strings.Builder
		b.Grow(len(s))
		for i := 0; i < len(s); i++ {
			c := s[i]
			switch {
			case c >= 'A' && c <= 'Z':
				b.WriteByte('A' + byte((int(c-'A')+shift)%26))
			case c >= 'a' && c <= 'z':
				b.WriteByte('a' + byte((int(c-'a')+shift)%26))
			default:
				b.WriteByte(c)
			}
		}
		rotated := b.String()
		if rem := len(rotated) % 4; rem != 0 {
			rotated += strings.Repeat("=", 4-rem)
		}
		decodedBytes, err := base64.StdEncoding.DecodeString(rotated)
		if err != nil {
			continue
		}
		decoded := string(decodedBytes)
		if reKodikHttpPrefix.MatchString(decoded) {
			if norm := catalog.SanitizeHTTPSURL(decoded); norm != "" {
				return norm
			}
		}
	}
	return ""
}

type KodikStreamResult struct {
	URL       string
	Quality   string
	Qualities []catalog.VideoQualityVariant
}

// ResolveKodikDirectHLS resolves direct .m3u8 links from a Kodik embed page via /ftor.
func ResolveKodikDirectHLS(ctx context.Context, client *http.Client, rawIframeURL, referer string) *KodikStreamResult {
	fullURL := IsAllowedKodikIframe(rawIframeURL)
	if fullURL == "" {
		return nil
	}
	if referer == "" {
		referer = "https://ru.yummyani.me/"
	}
	parsed, err := url.Parse(fullURL)
	if err != nil {
		return nil
	}

	html, err := doGetText(ctx, client, fullURL, map[string]string{"Referer": referer})
	if err != nil || html == "" {
		return nil
	}

	upMatch := reKodikUrlParams.FindStringSubmatch(html)
	vTypeMatch := reKodikVInfoType.FindStringSubmatch(html)
	if len(vTypeMatch) < 2 {
		vTypeMatch = reKodikVarType.FindStringSubmatch(html)
	}
	vIDMatch := reKodikVInfoID.FindStringSubmatch(html)
	if len(vIDMatch) < 2 {
		vIDMatch = reKodikVarVideoID.FindStringSubmatch(html)
	}
	vHashMatch := reKodikVInfoHash.FindStringSubmatch(html)

	if len(upMatch) < 2 || len(vTypeMatch) < 2 || len(vIDMatch) < 2 || len(vHashMatch) < 2 {
		return nil
	}

	var p struct {
		D      string `json:"d"`
		DSign  string `json:"d_sign"`
		PD     string `json:"pd"`
		PDSign string `json:"pd_sign"`
		Ref    string `json:"ref"`
		RefSig string `json:"ref_sign"`
	}
	if err := json.Unmarshal([]byte(upMatch[1]), &p); err != nil {
		return nil
	}
	decodedRef, _ := url.QueryUnescape(p.Ref)
	if decodedRef == "" {
		decodedRef = p.Ref
	}

	form := url.Values{
		"d":              {p.D},
		"d_sign":         {p.DSign},
		"pd":             {p.PD},
		"pd_sign":        {p.PDSign},
		"ref":            {decodedRef},
		"ref_sign":       {p.RefSig},
		"bad_user":       {"true"},
		"cdn_is_working": {"true"},
		"type":           {vTypeMatch[1]},
		"hash":           {vHashMatch[1]},
		"id":             {vIDMatch[1]},
		"info":           {"{}"},
	}

	origin := parsed.Scheme + "://" + parsed.Host
	ftorText, err := doPostFormText(ctx, client, origin+"/ftor", form, map[string]string{
		"Referer":          fullURL,
		"Origin":           origin,
		"X-Requested-With": "XMLHttpRequest",
	})
	if err != nil || ftorText == "" {
		return nil
	}

	var ftorResp struct {
		Links map[string][]struct {
			Src string `json:"src"`
		} `json:"links"`
	}
	if err := json.Unmarshal([]byte(ftorText), &ftorResp); err != nil {
		return nil
	}

	var variants []catalog.VideoQualityVariant
	for _, q := range []string{"2160", "1440", "1080", "720", "480"} {
		entries := ftorResp.Links[q]
		if len(entries) == 0 || entries[0].Src == "" {
			continue
		}
		if decoded := DecodeKodikLink(entries[0].Src); strings.HasPrefix(decoded, "https://") {
			h, _ := strconv.Atoi(q)
			variants = append(variants, catalog.VideoQualityVariant{
				Quality:    q + "p",
				Height:     h,
				StreamURL:  decoded,
				StreamType: "hls",
				Codec:      "HLS",
			})
		}
	}
	if len(variants) == 0 {
		return nil
	}
	return &KodikStreamResult{
		URL:       variants[0].StreamURL,
		Quality:   variants[0].Quality,
		Qualities: variants,
	}
}
