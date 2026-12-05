package api

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
)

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
