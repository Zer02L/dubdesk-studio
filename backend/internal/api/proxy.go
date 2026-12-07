package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	reHLSAttrURI     = regexp.MustCompile(`URI="([^"]+)"`)
	reHLSResolution  = regexp.MustCompile(`(?i)\bRESOLUTION=(\d+)\s*[x×]\s*(\d+)`)
	reHLSBandwidth   = regexp.MustCompile(`(?i)\bBANDWIDTH=(\d+)`)
	reTorrServeHash  = regexp.MustCompile(`^(?:[a-fA-F0-9]{40}|[a-zA-Z2-7]{32})$`)
	reDASHNumberFmt  = regexp.MustCompile(`\$Number(?:%0(\d+)d)?\$`)
	reDASHTimeFmt    = regexp.MustCompile(`\$Time(?:%0(\d+)d)?\$`)
	reISODurationSec = regexp.MustCompile(`^PT(?:(\d+)H)?(?:(\d+)M)?(?:(\d+(?:\.\d+)?)S)?$`)
)

const proxyBrowserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0.0.0 Safari/537.36"

var allowedImageHosts = []string{
	"shikimori.io",
	"shikimori.one",
	"desu.shikimori.one",
	"dere.shikimori.one",
	"anilibria.top",
	"static.anilibria.top",
	"anilibria.tv",
	"cdn.myanimelist.net",
	"images.metahub.space",
	"s4.anilist.co",
	"cdn.anidb.net",
	"cdn-eu.anidb.net",
	"img.anidb.net",
	"static.tvmaze.com",
	"episodes.metahub.space",
	"yani.tv",
	"yummyanime.tv",
	"ru.yummyani.me",
	"yummyani.me",
	"commons.wikimedia.org",
	"upload.wikimedia.org",
	"media.kitsu.app",
	"media.kitsu.io",
	"kitsu.io",
	"image.tmdb.org",
	"m.media-amazon.com",
	"static.wikia.nocookie.net",
	"cdn.donmai.us",
	"danbooru.donmai.us",
	"safebooru.org",
}

var allowedMediaHosts = []string{
	"archive.org",
	"commons.wikimedia.org",
	"upload.wikimedia.org",
	"cache.libria.fun",
	"anilibria.top",
	"rutube.ru",
	"firsts3.ru",
	"cdnjoyka.ru",
	"incvideo1.online",
	"animejoya.ru",
	"otakujoy.fun",
	"animejoy.ru",
	"solodcdn.com",
	"kodik-cdn.com",
	"kodik-storage.com",
	"yummyanime.tv",
	"old.yummyani.me",
	"ru.yummyani.me",
	"yummyani.me",
	"aksor.tv",
	"tut-video.net",
	"anisub.watchflix.tech",
	"watchflix.tech",
	"anisub.tv",
	"rtbcdn.ru",
	"jutsu.tv",
}

func (s *Server) registerProxyRoutes() {
	s.router.Get("/api/proxy/image", s.handleProxyImage)
	s.router.Get("/api/proxy/media", s.handleProxyMedia)
	s.router.Get("/api/proxy/torrserve", s.handleProxyTorrServe)
}

func (s *Server) resolveTorrServeTarget(hash, indexStr, name string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(s.deps.TorrServeURL), "/")
	if base == "" {
		return "", errors.New("torrserve is not configured")
	}
	h := strings.TrimSpace(hash)
	if !reTorrServeHash.MatchString(h) {
		return "", errors.New("invalid infohash")
	}
	idx := 1
	if strings.TrimSpace(indexStr) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(indexStr))
		if err != nil || n < 1 {
			return "", errors.New("invalid file index")
		}
		idx = n
	}
	fileName := strings.TrimSpace(name)
	if fileName == "" || strings.Contains(fileName, "/") || strings.Contains(fileName, "\\") {
		fileName = "video.mkv"
	}
	return base + "/stream/" + url.PathEscape(fileName) + "?link=" + url.QueryEscape(strings.ToLower(h)) + "&index=" + strconv.Itoa(idx) + "&play", nil
}

func (s *Server) resolveTorrServeProxyPath(raw string) (string, bool, error) {
	if !strings.HasPrefix(raw, "/api/proxy/torrserve?") {
		return "", false, nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", true, err
	}
	q := u.Query()
	target, err := s.resolveTorrServeTarget(q.Get("hash"), q.Get("index"), q.Get("name"))
	return target, true, err
}

func (s *Server) handleProxyTorrServe(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	targetURL, err := s.resolveTorrServeTarget(q.Get("hash"), q.Get("index"), q.Get("name"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	req, err := http.NewRequestWithContext(r.Context(), r.Method, targetURL, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if rng := r.Header.Get("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}

	client := s.mediaStreamClient
	if client == nil {
		client = newMediaStreamClient()
	}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		http.Error(w, "torrserve upstream error", http.StatusBadGateway)
		return
	}

	for _, hdr := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
		if val := resp.Header.Get(hdr); val != "" {
			w.Header().Set(hdr, val)
		}
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.WriteHeader(resp.StatusCode)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, resp.Body)
	}
}

func (s *Server) handleProxyImage(w http.ResponseWriter, r *http.Request) {
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	parsed, err := validateProxyURL(rawURL)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	client := &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			_, verr := validateProxyURL(req.URL.String())
			return verr
		},
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, parsed.String(), nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req.Header.Set("User-Agent", "DubDeskStudio/2.0")

	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		http.Error(w, "upstream image error", http.StatusBadGateway)
		return
	}

	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(strings.ToLower(ct), "image/") {
		http.Error(w, "upstream response is not an image", http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 8<<20))
}

func (s *Server) handleProxyMedia(w http.ResponseWriter, r *http.Request) {
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	parsed, err := validateAllowedMediaURL(rawURL)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if mode == "audio" {
		finalURL, err := resolveValidatedMediaURL(r.Context(), parsed)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		env := s.deps.MediaEnv.Detect(r.Context())
		if !env.Available {
			http.Error(w, "ffmpeg not available for audio transcoding", http.StatusServiceUnavailable)
			return
		}
		var errBuf bytes.Buffer
		cmd := exec.CommandContext(
			r.Context(),
			env.FFmpegPath,
			"-hide_banner",
			"-loglevel", "error",
			"-user_agent", proxyBrowserUserAgent,
			"-i", finalURL,
			"-vn",
			"-ac", "1",
			"-ar", "16000",
			"-b:a", "48k",
			"-f", "mp3",
			"pipe:1",
		)
		cmd.Stderr = &errBuf
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := cmd.Start(); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		_, _ = io.Copy(w, io.LimitReader(stdout, 32<<20))
		_ = cmd.Wait()
		return
	}

	client := s.mediaStreamClient
	if client == nil {
		client = newMediaStreamClient()
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, parsed.String(), nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req.Header.Set("User-Agent", proxyBrowserUserAgent)
	if ref := deriveMediaReferer(parsed.Hostname()); ref != "" {
		req.Header.Set("Referer", ref)
	}
	if rng := r.Header.Get("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}

	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		http.Error(w, "upstream media error", http.StatusBadGateway)
		return
	}

	finalURL := parsed
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL
	}
	if isDASHManifest(resp.Header.Get("Content-Type"), finalURL.Path, parsed.Path) {
		rawBytes, rerr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if rerr != nil {
			http.Error(w, rerr.Error(), http.StatusBadGateway)
			return
		}
		if bytes.Contains(rawBytes, []byte("<MPD")) {
			track := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("track")))
			hlsBytes, cerr := convertDASHToHLS(rawBytes, finalURL, track)
			if cerr != nil {
				http.Error(w, cerr.Error(), http.StatusBadGateway)
				return
			}
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
			w.WriteHeader(resp.StatusCode)
			_, _ = w.Write(hlsBytes)
			return
		}
		serveMediaFallback(w, resp, rawBytes)
		return
	}
	if isHLSPlaylist(resp.Header.Get("Content-Type"), finalURL.Path, parsed.Path) {
		rawBytes, rerr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if rerr != nil {
			http.Error(w, rerr.Error(), http.StatusBadGateway)
			return
		}
		if bytes.HasPrefix(bytes.TrimSpace(rawBytes), []byte("#EXTM3U")) {
			rewritten, werr := rewriteHLSPlaylist(rawBytes, finalURL)
			if werr != nil {
				http.Error(w, werr.Error(), http.StatusBadGateway)
				return
			}
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
			w.WriteHeader(resp.StatusCode)
			_, _ = w.Write(rewritten)
			return
		}
		serveMediaFallback(w, resp, rawBytes)
		return
	}

	for _, hdr := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
		if val := resp.Header.Get(hdr); val != "" {
			w.Header().Set(hdr, val)
		}
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 128<<20))
}

func validatedMediaCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 6 {
		return errors.New("too many redirects")
	}
	_, err := validateAllowedMediaURL(req.URL.String())
	return err
}

func newValidatedRedirectClient(timeout time.Duration, validator func(string) (*url.URL, error)) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 6 {
				return errors.New("too many redirects")
			}
			_, err := validator(req.URL.String())
			return err
		},
	}
}

func newMediaStreamClient() *http.Client {
	var tr *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		tr = base.Clone()
	} else {
		tr = &http.Transport{}
	}
	tr.ResponseHeaderTimeout = 15 * time.Second
	tr.IdleConnTimeout = 90 * time.Second
	tr.MaxIdleConnsPerHost = 16
	return &http.Client{
		Transport:     tr,
		CheckRedirect: validatedMediaCheckRedirect,
	}
}

func resolveValidatedMediaURL(ctx context.Context, parsed *url.URL) (string, error) {
	noRedirectClient := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	current := parsed
	for hop := 0; hop < 6; hop++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, current.String(), nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", proxyBrowserUserAgent)
		resp, err := noRedirectClient.Do(req)
		if err != nil {
			return "", err
		}
		status := resp.StatusCode
		loc := resp.Header.Get("Location")
		_ = resp.Body.Close()

		if status == http.StatusMethodNotAllowed || status == http.StatusForbidden {
			return current.String(), nil
		}
		if status >= 300 && status < 400 && loc != "" {
			nextRef, err := url.Parse(loc)
			if err != nil {
				return "", err
			}
			nextAbs := current.ResolveReference(nextRef)
			validated, verr := validateAllowedMediaURL(nextAbs.String())
			if verr != nil {
				return "", verr
			}
			current = validated
			continue
		}
		return current.String(), nil
	}
	return "", errors.New("too many media redirects")
}

func validateHTTPSHostAllowlist(rawURL string, allowlist []string, label string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return nil, errors.New("proxy only allows https URLs")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return nil, errors.New("missing host")
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return nil, errors.New("private host targets are forbidden")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return nil, errors.New("private IP targets are forbidden")
		}
	}
	for _, allowed := range allowlist {
		if host == allowed || strings.HasSuffix(host, "."+allowed) {
			return u, nil
		}
	}
	return nil, errors.New(label + " host not in allowlist")
}

func validateProxyURL(rawURL string) (*url.URL, error) {
	return validateHTTPSHostAllowlist(rawURL, allowedImageHosts, "image")
}

func deriveMediaReferer(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	switch {
	case h == "anisub.watchflix.tech" || strings.HasSuffix(h, ".watchflix.tech") || h == "anisub.tv" || strings.HasSuffix(h, ".anisub.tv"):
		return "https://anisub.tv/"
	case h == "solodcdn.com" || strings.HasSuffix(h, ".solodcdn.com") || h == "kodik-cdn.com" || strings.HasSuffix(h, ".kodik-cdn.com") || h == "kodik-storage.com" || strings.HasSuffix(h, ".kodik-storage.com"):
		return "https://kodikplayer.com/"
	case h == "cdnjoyka.ru" || strings.HasSuffix(h, ".cdnjoyka.ru") || h == "incvideo1.online" || strings.HasSuffix(h, ".incvideo1.online") || h == "animejoya.ru" || strings.HasSuffix(h, ".animejoya.ru"):
		return "https://otakujoy.fun/"
	case h == "rutube.ru" || strings.HasSuffix(h, ".rutube.ru") || h == "rtbcdn.ru" || strings.HasSuffix(h, ".rtbcdn.ru"):
		return "https://rutube.ru/"
	case h == "tut-video.net" || strings.HasSuffix(h, ".tut-video.net") || h == "aksor.tv" || strings.HasSuffix(h, ".aksor.tv"):
		return "https://player.aksor.tv/"
	case h == "ru.yummyani.me" || h == "yummyani.me" || strings.HasSuffix(h, ".yummyani.me"):
		return "https://ru.yummyani.me/"
	default:
		return ""
	}
}

func serveMediaFallback(w http.ResponseWriter, resp *http.Response, prefix []byte) {
	for _, hdr := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
		if val := resp.Header.Get(hdr); val != "" {
			w.Header().Set(hdr, val)
		}
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(prefix)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 128<<20))
}

func isDASHManifest(contentType, finalPath, origPath string) bool {
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "dash+xml") {
		return true
	}
	return strings.HasSuffix(strings.ToLower(finalPath), ".mpd") ||
		strings.HasSuffix(strings.ToLower(origPath), ".mpd")
}

func effectiveProxyResolutionHeight(width, height int) int {
	if width <= 0 && height <= 0 {
		return 0
	}
	switch {
	case height >= 2100 || width >= 3800:
		return max(height, 2160)
	case height >= 1400 || width >= 2500:
		return max(height, 1440)
	case height >= 1000 || width >= 1900:
		return max(height, 1080)
	case height >= 700 || width >= 1260:
		return max(height, 720)
	case height >= 460 || width >= 800:
		return max(height, 480)
	default:
		return height
	}
}

func isHLSPlaylist(contentType, finalPath, origPath string) bool {
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "mpegurl") {
		return true
	}
	return strings.HasSuffix(strings.ToLower(finalPath), ".m3u8") ||
		strings.HasSuffix(strings.ToLower(origPath), ".m3u8")
}

func rewriteHLSPlaylist(body []byte, baseURL *url.URL) ([]byte, error) {
	if baseURL == nil {
		return nil, errors.New("missing base URL for HLS playlist")
	}
	resolveProxy := func(rawRef string) (string, error) {
		refURL, err := url.Parse(strings.TrimSpace(rawRef))
		if err != nil {
			return "", err
		}
		abs := baseURL.ResolveReference(refURL)
		validated, verr := validateAllowedMediaURL(abs.String())
		if verr != nil {
			return "", verr
		}
		return "/api/proxy/media?mode=stream&url=" + url.QueryEscape(validated.String()), nil
	}

	type hlsVariant struct {
		infLine    string
		proxiedURI string
		effH       int
		bandwidth  int64
		origIdx    int
	}

	var headerLines []string
	var variants []hlsVariant
	pendingStreamInf := ""

	scanner := bufio.NewScanner(bytes.NewReader(body))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if pendingStreamInf == "" {
				headerLines = append(headerLines, "")
			}
			continue
		}
		if strings.HasPrefix(trimmed, "#EXT-X-STREAM-INF") {
			pendingStreamInf = line
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			var attrErr error
			rewrittenLine := reHLSAttrURI.ReplaceAllStringFunc(line, func(match string) string {
				if attrErr != nil {
					return match
				}
				sub := reHLSAttrURI.FindStringSubmatch(match)
				if len(sub) < 2 {
					return match
				}
				proxied, err := resolveProxy(sub[1])
				if err != nil {
					attrErr = err
					return match
				}
				return `URI="` + proxied + `"`
			})
			if attrErr != nil {
				return nil, attrErr
			}
			headerLines = append(headerLines, rewrittenLine)
			continue
		}

		// Validate every URI against the SSRF allowlist before filtering variants.
		proxied, err := resolveProxy(trimmed)
		if err != nil {
			return nil, err
		}
		if pendingStreamInf != "" {
			w, h := 0, 0
			if rm := reHLSResolution.FindStringSubmatch(pendingStreamInf); len(rm) > 2 {
				w, _ = strconv.Atoi(rm[1])
				h, _ = strconv.Atoi(rm[2])
			}
			var bw int64
			if bm := reHLSBandwidth.FindStringSubmatch(pendingStreamInf); len(bm) > 1 {
				bw, _ = strconv.ParseInt(bm[1], 10, 64)
			}
			variants = append(variants, hlsVariant{
				infLine:    pendingStreamInf,
				proxiedURI: proxied,
				effH:       effectiveProxyResolutionHeight(w, h),
				bandwidth:  bw,
				origIdx:    len(variants),
			})
			pendingStreamInf = ""
			continue
		}
		headerLines = append(headerLines, proxied)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}

	var out strings.Builder
	out.Grow(len(body) + len(body)/2)
	for _, line := range headerLines {
		out.WriteString(line)
		out.WriteByte('\n')
	}

	if len(variants) > 0 {
		minH := 0
		has720 := false
		has480 := false
		for _, v := range variants {
			if v.effH >= 720 {
				has720 = true
				break
			}
			if v.effH >= 480 {
				has480 = true
			}
		}
		if has720 {
			minH = 720
		} else if has480 {
			minH = 480
		}

		kept := make([]hlsVariant, 0, len(variants))
		for _, v := range variants {
			if v.effH > 0 && v.effH < minH {
				continue
			}
			kept = append(kept, v)
		}
		sort.SliceStable(kept, func(i, j int) bool {
			if kept[i].effH != kept[j].effH {
				return kept[i].effH > kept[j].effH
			}
			if kept[i].bandwidth != kept[j].bandwidth {
				return kept[i].bandwidth > kept[j].bandwidth
			}
			return kept[i].origIdx < kept[j].origIdx
		})
		for _, v := range kept {
			out.WriteString(v.infLine)
			out.WriteByte('\n')
			out.WriteString(v.proxiedURI)
			out.WriteByte('\n')
		}
	}

	return []byte(out.String()), nil
}

type mpdSegmentTimelineS struct {
	T *int64 `xml:"t,attr"`
	D int64  `xml:"d,attr"`
	R int    `xml:"r,attr"`
}

type mpdSegmentTemplate struct {
	Timescale       int64  `xml:"timescale,attr"`
	Duration        int64  `xml:"duration,attr"`
	StartNumber     int    `xml:"startNumber,attr"`
	Initialization  string `xml:"initialization,attr"`
	Media           string `xml:"media,attr"`
	SegmentTimeline *struct {
		S []mpdSegmentTimelineS `xml:"S"`
	} `xml:"SegmentTimeline"`
}

type mpdRepresentation struct {
	ID              string              `xml:"id,attr"`
	Bandwidth       int64               `xml:"bandwidth,attr"`
	Width           int                 `xml:"width,attr"`
	Height          int                 `xml:"height,attr"`
	Codecs          string              `xml:"codecs,attr"`
	MimeType        string              `xml:"mimeType,attr"`
	BaseURL         string              `xml:"BaseURL"`
	SegmentTemplate *mpdSegmentTemplate `xml:"SegmentTemplate"`
}

type mpdAdaptationSet struct {
	ContentType     string              `xml:"contentType,attr"`
	MimeType        string              `xml:"mimeType,attr"`
	Lang            string              `xml:"lang,attr"`
	BaseURL         string              `xml:"BaseURL"`
	SegmentTemplate *mpdSegmentTemplate `xml:"SegmentTemplate"`
	Representations []mpdRepresentation `xml:"Representation"`
}

type mpdPeriod struct {
	BaseURL        string             `xml:"BaseURL"`
	AdaptationSets []mpdAdaptationSet `xml:"AdaptationSet"`
}

type mpdDocument struct {
	MediaPresentationDuration string      `xml:"mediaPresentationDuration,attr"`
	BaseURL                   string      `xml:"BaseURL"`
	Periods                   []mpdPeriod `xml:"Period"`
}

func parseISODurationSeconds(raw string) float64 {
	m := reISODurationSec.FindStringSubmatch(strings.TrimSpace(raw))
	if len(m) == 0 {
		return 0
	}
	var total float64
	if m[1] != "" {
		h, _ := strconv.ParseFloat(m[1], 64)
		total += h * 3600
	}
	if m[2] != "" {
		minVal, _ := strconv.ParseFloat(m[2], 64)
		total += minVal * 60
	}
	if m[3] != "" {
		s, _ := strconv.ParseFloat(m[3], 64)
		total += s
	}
	return total
}

func mergeSegmentTemplates(parent, child *mpdSegmentTemplate) *mpdSegmentTemplate {
	if parent == nil && child == nil {
		return nil
	}
	merged := mpdSegmentTemplate{}
	if parent != nil {
		merged = *parent
	}
	if child != nil {
		if child.Timescale > 0 {
			merged.Timescale = child.Timescale
		}
		if child.Duration > 0 {
			merged.Duration = child.Duration
		}
		if child.StartNumber > 0 {
			merged.StartNumber = child.StartNumber
		}
		if child.Initialization != "" {
			merged.Initialization = child.Initialization
		}
		if child.Media != "" {
			merged.Media = child.Media
		}
		if child.SegmentTimeline != nil {
			merged.SegmentTimeline = child.SegmentTimeline
		}
	}
	if merged.Timescale <= 0 {
		merged.Timescale = 1
	}
	if merged.StartNumber <= 0 {
		merged.StartNumber = 1
	}
	return &merged
}

func resolveRelativeBaseURL(base *url.URL, raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return base, nil
	}
	ref, err := url.Parse(trimmed)
	if err != nil {
		return nil, err
	}
	return base.ResolveReference(ref), nil
}

func expandDASHTemplate(tmpl, repID string, bandwidth int64, number int, segTime int64) string {
	out := strings.ReplaceAll(tmpl, "$RepresentationID$", repID)
	out = strings.ReplaceAll(out, "$Bandwidth$", strconv.FormatInt(bandwidth, 10))
	out = reDASHNumberFmt.ReplaceAllStringFunc(out, func(m string) string {
		sub := reDASHNumberFmt.FindStringSubmatch(m)
		if len(sub) > 1 && sub[1] != "" {
			width, _ := strconv.Atoi(sub[1])
			return fmt.Sprintf("%0*d", width, number)
		}
		return strconv.Itoa(number)
	})
	out = reDASHTimeFmt.ReplaceAllStringFunc(out, func(m string) string {
		sub := reDASHTimeFmt.FindStringSubmatch(m)
		if len(sub) > 1 && sub[1] != "" {
			width, _ := strconv.Atoi(sub[1])
			return fmt.Sprintf("%0*d", width, segTime)
		}
		return strconv.FormatInt(segTime, 10)
	})
	return out
}

func buildDASHMediaPlaylist(repBase *url.URL, rep mpdRepresentation, tmpl *mpdSegmentTemplate, totalDurSec float64) ([]byte, error) {
	if tmpl == nil || tmpl.Media == "" {
		return nil, errors.New("DASH representation missing SegmentTemplate media")
	}

	resolveAndProxy := func(rel string) (string, error) {
		ref, err := url.Parse(strings.TrimSpace(rel))
		if err != nil {
			return "", err
		}
		abs := repBase.ResolveReference(ref)
		validated, verr := validateAllowedMediaURL(abs.String())
		if verr != nil {
			return "", verr
		}
		return "/api/proxy/media?mode=stream&url=" + url.QueryEscape(validated.String()), nil
	}

	var initProxied string
	if tmpl.Initialization != "" {
		initRel := expandDASHTemplate(tmpl.Initialization, rep.ID, rep.Bandwidth, tmpl.StartNumber, 0)
		var err error
		initProxied, err = resolveAndProxy(initRel)
		if err != nil {
			return nil, err
		}
	}

	type segEntry struct {
		proxiedURL string
		durSec     float64
	}
	var segments []segEntry
	maxDurSec := 1.0
	curNum := tmpl.StartNumber
	var curTime int64

	if tmpl.SegmentTimeline != nil && len(tmpl.SegmentTimeline.S) > 0 {
		for _, s := range tmpl.SegmentTimeline.S {
			if s.T != nil {
				curTime = *s.T
			}
			if s.D <= 0 {
				continue
			}
			repeat := 1
			if s.R > 0 {
				repeat += s.R
			}
			durSec := float64(s.D) / float64(tmpl.Timescale)
			if durSec > maxDurSec {
				maxDurSec = durSec
			}
			for k := 0; k < repeat; k++ {
				if len(segments) >= 10000 {
					break
				}
				rel := expandDASHTemplate(tmpl.Media, rep.ID, rep.Bandwidth, curNum, curTime)
				proxied, err := resolveAndProxy(rel)
				if err != nil {
					return nil, err
				}
				segments = append(segments, segEntry{proxiedURL: proxied, durSec: durSec})
				curNum++
				curTime += s.D
			}
			if len(segments) >= 10000 {
				break
			}
		}
	} else if tmpl.Duration > 0 && totalDurSec > 0 {
		segDur := float64(tmpl.Duration) / float64(tmpl.Timescale)
		if segDur > 0 {
			maxDurSec = segDur
			count := min(10000, int(math.Ceil(totalDurSec/segDur)))
			for k := 0; k < count; k++ {
				dur := segDur
				if k == count-1 {
					rem := totalDurSec - float64(k)*segDur
					if rem > 0.01 && rem < segDur {
						dur = rem
					}
				}
				rel := expandDASHTemplate(tmpl.Media, rep.ID, rep.Bandwidth, curNum, curTime)
				proxied, err := resolveAndProxy(rel)
				if err != nil {
					return nil, err
				}
				segments = append(segments, segEntry{proxiedURL: proxied, durSec: dur})
				curNum++
				curTime += tmpl.Duration
			}
		}
	}
	if len(segments) == 0 {
		return nil, errors.New("DASH representation produced zero segments")
	}

	targetDur := max(1, int(math.Ceil(maxDurSec)))
	var out strings.Builder
	out.Grow(len(segments) * 96)
	fmt.Fprintf(&out, "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:%d\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-MEDIA-SEQUENCE:%d\n",
		targetDur, tmpl.StartNumber)
	if initProxied != "" {
		fmt.Fprintf(&out, "#EXT-X-MAP:URI=\"%s\"\n", initProxied)
	}
	for _, seg := range segments {
		fmt.Fprintf(&out, "#EXTINF:%s,\n%s\n", strconv.FormatFloat(seg.durSec, 'f', 6, 64), seg.proxiedURL)
	}
	out.WriteString("#EXT-X-ENDLIST\n")
	return []byte(out.String()), nil
}

func convertDASHToHLS(body []byte, baseURL *url.URL, track string) ([]byte, error) {
	if baseURL == nil {
		return nil, errors.New("missing base URL for DASH manifest")
	}
	var mpd mpdDocument
	if err := xml.Unmarshal(body, &mpd); err != nil {
		return nil, err
	}
	if len(mpd.Periods) == 0 {
		return nil, errors.New("DASH manifest has no Period elements")
	}

	mpdBase, err := resolveRelativeBaseURL(baseURL, mpd.BaseURL)
	if err != nil {
		return nil, err
	}
	totalDurSec := parseISODurationSeconds(mpd.MediaPresentationDuration)

	type selectedRep struct {
		rep      mpdRepresentation
		tmpl     *mpdSegmentTemplate
		repBase  *url.URL
		effH     int
		lang     string
		mimeType string
	}

	var videoReps []selectedRep
	var audioReps []selectedRep
	for _, period := range mpd.Periods {
		pBase, perr := resolveRelativeBaseURL(mpdBase, period.BaseURL)
		if perr != nil {
			return nil, perr
		}
		for _, as := range period.AdaptationSets {
			asBase, aerr := resolveRelativeBaseURL(pBase, as.BaseURL)
			if aerr != nil {
				return nil, aerr
			}
			ct := strings.ToLower(strings.TrimSpace(as.ContentType))
			asMime := strings.ToLower(strings.TrimSpace(as.MimeType))
			for _, rep := range as.Representations {
				rBase, rerr := resolveRelativeBaseURL(asBase, rep.BaseURL)
				if rerr != nil {
					return nil, rerr
				}
				repMime := strings.ToLower(strings.TrimSpace(rep.MimeType))
				if repMime == "" {
					repMime = asMime
				}
				tmpl := mergeSegmentTemplates(as.SegmentTemplate, rep.SegmentTemplate)
				if tmpl == nil {
					continue
				}
				isVideo := ct == "video" || strings.HasPrefix(repMime, "video/")
				isAudio := ct == "audio" || strings.HasPrefix(repMime, "audio/")
				switch {
				case isVideo:
					videoReps = append(videoReps, selectedRep{
						rep:      rep,
						tmpl:     tmpl,
						repBase:  rBase,
						effH:     effectiveProxyResolutionHeight(rep.Width, rep.Height),
						mimeType: repMime,
					})
				case isAudio:
					audioReps = append(audioReps, selectedRep{
						rep:      rep,
						tmpl:     tmpl,
						repBase:  rBase,
						lang:     strings.ToLower(strings.TrimSpace(as.Lang)),
						mimeType: repMime,
					})
				}
			}
		}
	}

	if len(videoReps) == 0 {
		return nil, errors.New("DASH manifest contains no video representation")
	}

	minH := 0
	has720 := false
	has480 := false
	for _, vr := range videoReps {
		if vr.effH >= 720 {
			has720 = true
			break
		}
		if vr.effH >= 480 {
			has480 = true
		}
	}
	if has720 {
		minH = 720
	} else if has480 {
		minH = 480
	} else {
		// Reject purely <480p manifests when dimensions are explicit.
		allExplicitSub480 := true
		for _, vr := range videoReps {
			if vr.effH == 0 {
				allExplicitSub480 = false
				break
			}
		}
		if allExplicitSub480 {
			return nil, errors.New("DASH manifest has only <480p video representations")
		}
	}

	filteredVideos := make([]selectedRep, 0, len(videoReps))
	for _, vr := range videoReps {
		if vr.effH > 0 && vr.effH < minH {
			continue
		}
		filteredVideos = append(filteredVideos, vr)
	}
	sort.SliceStable(filteredVideos, func(i, j int) bool {
		if filteredVideos[i].effH != filteredVideos[j].effH {
			return filteredVideos[i].effH > filteredVideos[j].effH
		}
		return filteredVideos[i].rep.Bandwidth > filteredVideos[j].rep.Bandwidth
	})
	bestVideo := filteredVideos[0]

	var bestAudio *selectedRep
	if len(audioReps) > 0 {
		sort.SliceStable(audioReps, func(i, j int) bool {
			jpI := audioReps[i].lang == "jpn" || audioReps[i].lang == "ja"
			jpJ := audioReps[j].lang == "jpn" || audioReps[j].lang == "ja"
			if jpI != jpJ {
				return jpI
			}
			return audioReps[i].rep.Bandwidth > audioReps[j].rep.Bandwidth
		})
		bestAudio = &audioReps[0]
	}

	switch track {
	case "video":
		return buildDASHMediaPlaylist(bestVideo.repBase, bestVideo.rep, bestVideo.tmpl, totalDurSec)
	case "audio":
		if bestAudio == nil {
			return nil, errors.New("DASH manifest contains no audio representation")
		}
		return buildDASHMediaPlaylist(bestAudio.repBase, bestAudio.rep, bestAudio.tmpl, totalDurSec)
	}

	// Validate segments in the master request too so disallowed segment hosts fail fast.
	if _, err := buildDASHMediaPlaylist(bestVideo.repBase, bestVideo.rep, bestVideo.tmpl, totalDurSec); err != nil {
		return nil, err
	}
	if bestAudio != nil {
		if _, err := buildDASHMediaPlaylist(bestAudio.repBase, bestAudio.rep, bestAudio.tmpl, totalDurSec); err != nil {
			return nil, err
		}
	}

	escapedMPD := url.QueryEscape(baseURL.String())
	bw := bestVideo.rep.Bandwidth
	if bw <= 0 {
		bw = 1500000
	}
	var codecs []string
	if bestVideo.rep.Codecs != "" {
		codecs = append(codecs, bestVideo.rep.Codecs)
	}
	if bestAudio != nil {
		bw += bestAudio.rep.Bandwidth
		if bestAudio.rep.Codecs != "" {
			codecs = append(codecs, bestAudio.rep.Codecs)
		}
	}

	var out strings.Builder
	out.WriteString("#EXTM3U\n#EXT-X-VERSION:7\n")
	if bestAudio != nil {
		fmt.Fprintf(&out, `#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="aud",NAME="Original",DEFAULT=YES,AUTOSELECT=YES,URI="/api/proxy/media?mode=stream&track=audio&url=%s"`+"\n", escapedMPD)
	}
	fmt.Fprintf(&out, "#EXT-X-STREAM-INF:BANDWIDTH=%d", bw)
	if bestVideo.rep.Width > 0 && bestVideo.rep.Height > 0 {
		fmt.Fprintf(&out, ",RESOLUTION=%dx%d", bestVideo.rep.Width, bestVideo.rep.Height)
	}
	if len(codecs) > 0 {
		fmt.Fprintf(&out, `,CODECS="%s"`, strings.Join(codecs, ","))
	}
	if bestAudio != nil {
		out.WriteString(`,AUDIO="aud"`)
	}
	out.WriteByte('\n')
	fmt.Fprintf(&out, "/api/proxy/media?mode=stream&track=video&url=%s\n", escapedMPD)
	return []byte(out.String()), nil
}

func validateAllowedMediaURL(rawURL string) (*url.URL, error) {
	return validateHTTPSHostAllowlist(rawURL, allowedMediaHosts, "media")
}
