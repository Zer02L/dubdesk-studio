package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestBuildFrontendHandlerCacheAndMimeHeaders(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html":                  {Data: []byte("<html>ok</html>")},
		"assets/index-abc123.js":      {Data: []byte("console.log('ok')")},
		"assets/jassub-worker.wasm":   {Data: []byte("\x00asm\x01\x00\x00\x00")},
	}
	h := buildFrontendHandlerFromFS(fsys)

	// 1. Content-hashed assets receive long immutable cache headers.
	reqAsset := httptest.NewRequest(http.MethodGet, "/assets/index-abc123.js", nil)
	recAsset := httptest.NewRecorder()
	h.ServeHTTP(recAsset, reqAsset)
	if recAsset.Code != http.StatusOK {
		t.Fatalf("expected 200 for asset, got %d", recAsset.Code)
	}
	if got := recAsset.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("expected immutable Cache-Control on /assets/, got %q", got)
	}

	// 2. WASM asset receives application/wasm Content-Type and immutable cache.
	reqWasm := httptest.NewRequest(http.MethodGet, "/assets/jassub-worker.wasm", nil)
	recWasm := httptest.NewRecorder()
	h.ServeHTTP(recWasm, reqWasm)
	if recWasm.Code != http.StatusOK {
		t.Fatalf("expected 200 for wasm, got %d", recWasm.Code)
	}
	if got := recWasm.Header().Get("Content-Type"); got != "application/wasm" {
		t.Fatalf("expected application/wasm Content-Type, got %q", got)
	}
	if got := recWasm.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("expected immutable Cache-Control on wasm asset, got %q", got)
	}

	// 3. index.html and SPA fallback receive no-cache.
	for _, path := range []string{"/", "/studio/some-deep-link"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for %s, got %d", path, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Fatalf("expected no-cache on %s, got %q", path, got)
		}
	}
}
