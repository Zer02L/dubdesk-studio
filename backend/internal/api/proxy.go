package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"time"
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
	"img.anidb.net",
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
	"yummyani.me",
	"anisub.watchflix.tech",
	"watchflix.tech",
	"anisub.tv",
}

func (s *Server) registerProxyRoutes() {
	s.router.Get("/api/proxy/image", s.handleProxyImage)
	s.router.Get("/api/proxy/media", s.handleProxyMedia)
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

func validateAllowedMediaURL(rawURL string) (*url.URL, error) {
	return validateHTTPSHostAllowlist(rawURL, allowedMediaHosts, "media")
}
