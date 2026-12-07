package api

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestHandleProxyMediaStreamSkipsHeadHopAndChecksRedirects(t *testing.T) {
	var mu sync.Mutex
	var methods []string
	var ranges []string

	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		methods = append(methods, r.Method)
		ranges = append(ranges, r.Header.Get("Range"))
		mu.Unlock()

		switch r.URL.Path {
		case "/redirect-ok":
			http.Redirect(w, r, "https://cdnjoyka.ru/final.mp4", http.StatusFound)
			return
		case "/redirect-evil":
			http.Redirect(w, r, "https://evil.example.com/secret.mp4", http.StatusFound)
			return
		default:
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Range", "bytes 0-15/1024")
			w.Header().Set("Accept-Ranges", "bytes")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("0123456789abcdef"))
		}
	}))
	defer upstream.Close()

	srv := NewServer(Dependencies{Version: "test"})
	if srv.mediaStreamClient.Timeout != 0 {
		t.Fatalf("expected streaming media client to have no global Timeout, got %v", srv.mediaStreamClient.Timeout)
	}

	baseTr := srv.mediaStreamClient.Transport.(*http.Transport).Clone()
	baseTr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // test-only self-signed TLS server
	baseTr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, upstream.Listener.Addr().String())
	}
	srv.mediaStreamClient.Transport = baseTr

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Direct stream Range request: must perform 1 GET and 0 HEAD requests.
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/proxy/media?mode=stream&url="+url.QueryEscape("https://archive.org/ep1.mp4"), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=0-15")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()

	if res.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content, got %d (%s)", res.StatusCode, string(body))
	}
	if string(body) != "0123456789abcdef" {
		t.Fatalf("unexpected proxied body: %q", string(body))
	}

	mu.Lock()
	gotMethods := append([]string(nil), methods...)
	gotRanges := append([]string(nil), ranges...)
	mu.Unlock()

	if len(gotMethods) != 1 || gotMethods[0] != http.MethodGet {
		t.Fatalf("expected exactly 1 GET request and 0 HEAD requests, got %v", gotMethods)
	}
	if gotRanges[0] != "bytes=0-15" {
		t.Fatalf("expected Range header forwarded, got %q", gotRanges[0])
	}

	// 2. Allowed-host redirect succeeds.
	okRes, err := http.Get(ts.URL + "/api/proxy/media?mode=stream&url=" + url.QueryEscape("https://archive.org/redirect-ok"))
	if err != nil {
		t.Fatal(err)
	}
	_ = okRes.Body.Close()
	if okRes.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected allowed redirect to succeed, got %d", okRes.StatusCode)
	}

	// 3. Disallowed-host redirect is blocked by CheckRedirect.
	badRes, err := http.Get(ts.URL + "/api/proxy/media?mode=stream&url=" + url.QueryEscape("https://archive.org/redirect-evil"))
	if err != nil {
		t.Fatal(err)
	}
	_ = badRes.Body.Close()
	if badRes.StatusCode != http.StatusBadGateway {
		t.Fatalf("expected disallowed redirect to fail with 502, got %d", badRes.StatusCode)
	}
}

func TestHandleProxyMediaHLSRewriteAndSSRF(t *testing.T) {
	srv := NewServer(Dependencies{Version: "test"})
	srv.mediaStreamClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/hls/master.m3u8":
				playlist := strings.Join([]string{
					"#EXTM3U",
					`#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="aud",NAME="Japanese",URI="audio/ja.m3u8"`,
					`#EXT-X-KEY:METHOD=AES-128,URI="key.bin"`,
					"#EXTINF:4.0,",
					"seg001.ts",
				}, "\n")
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/vnd.apple.mpegurl"}},
					Body:       io.NopCloser(bytes.NewBufferString(playlist)),
					Request:    r,
				}, nil
			case "/hls/evil.m3u8":
				playlist := "#EXTM3U\n#EXTINF:4.0,\nhttps://evil.example.com/seg.ts\n"
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/vnd.apple.mpegurl"}},
					Body:       io.NopCloser(bytes.NewBufferString(playlist)),
					Request:    r,
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader("not found")),
					Request:    r,
				}, nil
			}
		}),
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Valid playlist rewrites relative segment, EXT-X-KEY URI, and EXT-X-MEDIA URI via /api/proxy/media.
	res, err := http.Get(ts.URL + "/api/proxy/media?mode=stream&url=" + url.QueryEscape("https://archive.org/hls/master.m3u8"))
	if err != nil {
		t.Fatal(err)
	}
	bodyBytes, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()

	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for rewritten playlist, got %d (%s)", res.StatusCode, string(bodyBytes))
	}
	if ct := res.Header.Get("Content-Type"); !strings.Contains(ct, "mpegurl") {
		t.Fatalf("expected mpegurl Content-Type, got %q", ct)
	}
	bodyStr := string(bodyBytes)
	wantSeg := "/api/proxy/media?mode=stream&url=" + url.QueryEscape("https://archive.org/hls/seg001.ts")
	wantKey := `URI="/api/proxy/media?mode=stream&url=` + url.QueryEscape("https://archive.org/hls/key.bin") + `"`
	wantAud := `URI="/api/proxy/media?mode=stream&url=` + url.QueryEscape("https://archive.org/hls/audio/ja.m3u8") + `"`
	for _, want := range []string{wantSeg, wantKey, wantAud} {
		if !strings.Contains(bodyStr, want) {
			t.Fatalf("rewritten playlist missing %q:\n%s", want, bodyStr)
		}
	}

	// 2. Playlist referencing an unallowed host is rejected by SSRF allowlist with 502.
	badRes, err := http.Get(ts.URL + "/api/proxy/media?mode=stream&url=" + url.QueryEscape("https://archive.org/hls/evil.m3u8"))
	if err != nil {
		t.Fatal(err)
	}
	_ = badRes.Body.Close()
	if badRes.StatusCode != http.StatusBadGateway {
		t.Fatalf("expected 502 when playlist links to disallowed host, got %d", badRes.StatusCode)
	}
}

func TestProxyTorrServe(t *testing.T) {
	torrSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/stream/ep03.mkv" || r.URL.Query().Get("link") != "0123456789abcdef0123456789abcdef01234567" || r.URL.Query().Get("index") != "2" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Range") != "bytes=0-3" {
			http.Error(w, "missing range", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "video/x-matroska")
		w.Header().Set("Content-Range", "bytes 0-3/10")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("MKV!"))
	}))
	defer torrSrv.Close()

	srv := NewServer(Dependencies{TorrServeURL: torrSrv.URL})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/proxy/torrserve?hash=0123456789abcdef0123456789abcdef01234567&index=2&name=ep03.mkv", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=0-3")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content, got %d", res.StatusCode)
	}
	body, _ := io.ReadAll(res.Body)
	if string(body) != "MKV!" {
		t.Fatalf("expected MKV!, got %q", string(body))
	}

	// Invalid hash must be rejected with 400.
	badRes, err := http.Get(ts.URL + "/api/proxy/torrserve?hash=invalid&index=1")
	if err != nil {
		t.Fatal(err)
	}
	_ = badRes.Body.Close()
	if badRes.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid hash, got %d", badRes.StatusCode)
	}
}
