package main

import (
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"
)

func init() {
	_ = mime.AddExtensionType(".wasm", "application/wasm")
}

//go:embed all:dist
var embeddedFrontend embed.FS

func buildFrontendHandler(devProxyURL string) (http.Handler, error) {
	if strings.TrimSpace(devProxyURL) != "" {
		target, err := url.Parse(devProxyURL)
		if err != nil {
			return nil, err
		}
		proxy := httputil.NewSingleHostReverseProxy(target)
		return proxy, nil
	}

	distFS, err := fs.Sub(embeddedFrontend, "dist")
	if err != nil {
		return nil, err
	}
	return buildFrontendHandlerFromFS(distFS), nil
}

func buildFrontendHandlerFromFS(distFS fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(distFS))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if clean == "" || clean == "." {
			clean = "index.html"
		}
		if f, err := distFS.Open(clean); err == nil {
			info, statErr := f.Stat()
			_ = f.Close()
			if statErr == nil && !info.IsDir() {
				if strings.HasPrefix(clean, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else if clean == "index.html" {
					w.Header().Set("Cache-Control", "no-cache")
				}
				if strings.HasSuffix(clean, ".wasm") {
					w.Header().Set("Content-Type", "application/wasm")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		// SPA fallback to index.html if present; otherwise helpful placeholder
		if f, err := distFS.Open("index.html"); err == nil {
			_ = f.Close()
			w.Header().Set("Cache-Control", "no-cache")
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/"
			fileServer.ServeHTTP(w, r2)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("DubDesk Studio backend running. Build frontend into cmd/dubdesk/dist or pass --dev-proxy http://localhost:5173"))
	})
}
