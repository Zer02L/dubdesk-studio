package api

import (
	"bytes"
	"io"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
)

func (s *Server) registerProxyRoutes() {
	s.router.Get("/api/proxy/image", s.handleProxyImage)
	s.router.Get("/api/proxy/media", s.handleProxyMedia)
	s.router.Get("/api/proxy/torrserve", s.handleProxyTorrServe)
}

func (s *Server) handleProxyImage(w http.ResponseWriter, r *http.Request) {
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	parsed, err := validateProxyURL(rawURL)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	client := s.imageProxyClient
	if client == nil {
		client = newImageProxyClient()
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
			rep := strings.TrimSpace(r.URL.Query().Get("rep"))
			hlsBytes, cerr := convertDASHToHLSRep(rawBytes, finalURL, track, rep)
			if cerr != nil {
				http.Error(w, cerr.Error(), http.StatusBadGateway)
				return
			}
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.Header().Set("Content-Length", strconv.Itoa(len(hlsBytes)))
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
			w.Header().Set("Content-Length", strconv.Itoa(len(rewritten)))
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
