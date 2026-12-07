package api

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var reTorrServeHash = regexp.MustCompile(`^(?:[a-fA-F0-9]{40}|[a-zA-Z2-7]{32})$`)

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
