package api

import (
	"bytes"
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
	"github.com/dubdesk/dubdesk-studio/backend/internal/media"
	"github.com/dubdesk/dubdesk-studio/backend/internal/proc"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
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
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/proxy/media?mode=stream&url="+url.QueryEscape("https://firsts3.ru/ep1.mp4"), nil)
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
	okRes, err := http.Get(ts.URL + "/api/proxy/media?mode=stream&url=" + url.QueryEscape("https://firsts3.ru/redirect-ok"))
	if err != nil {
		t.Fatal(err)
	}
	_ = okRes.Body.Close()
	if okRes.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected allowed redirect to succeed, got %d", okRes.StatusCode)
	}

	// 3. Disallowed-host redirect is blocked by CheckRedirect.
	badRes, err := http.Get(ts.URL + "/api/proxy/media?mode=stream&url=" + url.QueryEscape("https://firsts3.ru/redirect-evil"))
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
	res, err := http.Get(ts.URL + "/api/proxy/media?mode=stream&url=" + url.QueryEscape("https://firsts3.ru/hls/master.m3u8"))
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
	wantSeg := "/api/proxy/media?mode=stream&url=" + url.QueryEscape("https://firsts3.ru/hls/seg001.ts")
	wantKey := `URI="/api/proxy/media?mode=stream&url=` + url.QueryEscape("https://firsts3.ru/hls/key.bin") + `"`
	wantAud := `URI="/api/proxy/media?mode=stream&url=` + url.QueryEscape("https://firsts3.ru/hls/audio/ja.m3u8") + `"`
	for _, want := range []string{wantSeg, wantKey, wantAud} {
		if !strings.Contains(bodyStr, want) {
			t.Fatalf("rewritten playlist missing %q:\n%s", want, bodyStr)
		}
	}

	// 2. Playlist referencing an unallowed host is rejected by SSRF allowlist with 502.
	badRes, err := http.Get(ts.URL + "/api/proxy/media?mode=stream&url=" + url.QueryEscape("https://firsts3.ru/hls/evil.m3u8"))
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

func TestHandleProxyMediaHLSMasterQualityFiltering(t *testing.T) {
	srv := NewServer(Dependencies{Version: "test"})
	srv.mediaStreamClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			var playlist string
			switch r.URL.Path {
			case "/hls/hd-master.m3u8":
				playlist = strings.Join([]string{
					"#EXTM3U",
					"#EXT-X-VERSION:3",
					"#EXT-X-STREAM-INF:BANDWIDTH=400000,RESOLUTION=256x144",
					"144.m3u8",
					"#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=640x360",
					"360.m3u8",
					"#EXT-X-STREAM-INF:BANDWIDTH=1200000,RESOLUTION=848x476",
					"476.m3u8",
					"#EXT-X-STREAM-INF:BANDWIDTH=2100000,RESOLUTION=1280x720",
					"720.m3u8",
					"#EXT-X-STREAM-INF:BANDWIDTH=3400000,RESOLUTION=1920x1080",
					"1080.m3u8",
				}, "\n")
			case "/hls/old-master.m3u8":
				playlist = strings.Join([]string{
					"#EXTM3U",
					"#EXT-X-STREAM-INF:BANDWIDTH=500000,RESOLUTION=426x240",
					"240.m3u8",
					"#EXT-X-STREAM-INF:BANDWIDTH=700000,RESOLUTION=640x360",
					"360.m3u8",
					"#EXT-X-STREAM-INF:BANDWIDTH=1000000,RESOLUTION=640x480",
					"480.m3u8",
				}, "\n")
			case "/hls/evil-variant.m3u8":
				playlist = strings.Join([]string{
					"#EXTM3U",
					"#EXT-X-STREAM-INF:BANDWIDTH=3400000,RESOLUTION=1920x1080",
					"1080.m3u8",
					"#EXT-X-STREAM-INF:BANDWIDTH=1000000,RESOLUTION=640x480",
					"https://evil.example.com/480.m3u8",
				}, "\n")
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/vnd.apple.mpegurl"}},
				Body:       io.NopCloser(strings.NewReader(playlist)),
				Request:    r,
			}, nil
		}),
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Master playlist with 144p..1080p drops <480p and preserves 1080p -> 720p -> 480p (476p).
	res, err := http.Get(ts.URL + "/api/proxy/media?mode=stream&url=" + url.QueryEscape("https://rtbcdn.ru/hls/hd-master.m3u8"))
	if err != nil {
		t.Fatal(err)
	}
	hdBytes, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", res.StatusCode, string(hdBytes))
	}
	hdStr := string(hdBytes)
	for _, unwanted := range []string{"144.m3u8", "360.m3u8"} {
		if strings.Contains(hdStr, unwanted) {
			t.Fatalf("did not expect sub-480p variant %s in filtered master:\n%s", unwanted, hdStr)
		}
	}
	idx1080 := strings.Index(hdStr, "1080.m3u8")
	idx720 := strings.Index(hdStr, "720.m3u8")
	idx476 := strings.Index(hdStr, "476.m3u8")
	if idx1080 < 0 || idx720 < 0 || idx476 < 0 || idx1080 > idx720 || idx720 > idx476 {
		t.Fatalf("expected 1080p -> 720p -> 480p (476p) in filtered master:\n%s", hdStr)
	}

	// 2. Old anime master without >=720p drops 240p/360p and preserves 480p.
	oldRes, err := http.Get(ts.URL + "/api/proxy/media?mode=stream&url=" + url.QueryEscape("https://rtbcdn.ru/hls/old-master.m3u8"))
	if err != nil {
		t.Fatal(err)
	}
	oldBytes, _ := io.ReadAll(oldRes.Body)
	_ = oldRes.Body.Close()
	oldStr := string(oldBytes)
	if oldRes.StatusCode != http.StatusOK || strings.Contains(oldStr, "240.m3u8") || strings.Contains(oldStr, "360.m3u8") || !strings.Contains(oldStr, "480.m3u8") {
		t.Fatalf("expected only 480p fallback preserved:\n%s", oldStr)
	}

	// 3. Disallowed host on a dropped 480p variant still fails SSRF check with 502.
	badRes, err := http.Get(ts.URL + "/api/proxy/media?mode=stream&url=" + url.QueryEscape("https://rtbcdn.ru/hls/evil-variant.m3u8"))
	if err != nil {
		t.Fatal(err)
	}
	_ = badRes.Body.Close()
	if badRes.StatusCode != http.StatusBadGateway {
		t.Fatalf("expected 502 for disallowed variant host, got %d", badRes.StatusCode)
	}
}

func TestHandleProxyMediaDASHToHLS(t *testing.T) {
	mpdValid := `<?xml version="1.0" encoding="utf-8"?>
<MPD xmlns="urn:mpeg:dash:schema:mpd:2011" type="static" mediaPresentationDuration="PT1M30.0S">
  <Period id="0" start="PT0.0S">
    <AdaptationSet id="0" contentType="video">
      <Representation id="low" mimeType="video/mp4" codecs="avc1.42c01f" bandwidth="600000" width="640" height="360">
        <SegmentTemplate timescale="90000" initialization="init-$RepresentationID$.m4s" media="chunk-$RepresentationID$-$Number%05d$.m4s" startNumber="1">
          <SegmentTimeline><S t="0" d="2700000" /></SegmentTimeline>
        </SegmentTemplate>
      </Representation>
      <Representation id="sd" mimeType="video/mp4" codecs="avc1.4d401e" bandwidth="900000" width="854" height="480">
        <SegmentTemplate timescale="90000" initialization="init-$RepresentationID$.m4s" media="chunk-$RepresentationID$-$Number%05d$.m4s" startNumber="1">
          <SegmentTimeline><S t="0" d="2700000" r="1" /></SegmentTimeline>
        </SegmentTemplate>
      </Representation>
      <Representation id="hd" mimeType="video/mp4" codecs="avc1.4d401f" bandwidth="1000000" width="1280" height="720">
        <SegmentTemplate timescale="90000" initialization="init-$RepresentationID$.m4s" media="chunk-$RepresentationID$-$Number%05d$.m4s" startNumber="1">
          <SegmentTimeline><S t="0" d="2700000" r="1" /></SegmentTimeline>
        </SegmentTemplate>
      </Representation>
      <Representation id="0" mimeType="video/mp4" codecs="avc1.4d4028" bandwidth="1200000" width="1920" height="1080">
        <SegmentTemplate timescale="90000" initialization="init-stream$RepresentationID$.m4s" media="chunk-stream$RepresentationID$-$Number%05d$.m4s" startNumber="1">
          <SegmentTimeline><S t="0" d="2700000" r="2" /></SegmentTimeline>
        </SegmentTemplate>
      </Representation>
    </AdaptationSet>
    <AdaptationSet id="1" contentType="audio" lang="jpn">
      <Representation id="1" mimeType="audio/mp4" codecs="mp4a.40.2" bandwidth="160000">
        <SegmentTemplate timescale="44100" initialization="init-stream$RepresentationID$.m4s" media="chunk-stream$RepresentationID$-$Number%05d$.m4s" startNumber="1">
          <SegmentTimeline><S t="0" d="1323000" r="1" /></SegmentTimeline>
        </SegmentTemplate>
      </Representation>
    </AdaptationSet>
  </Period>
</MPD>`
	mpdEvil := `<?xml version="1.0" encoding="utf-8"?>
<MPD xmlns="urn:mpeg:dash:schema:mpd:2011" type="static">
  <BaseURL>https://evil.example.com/media/</BaseURL>
  <Period id="0">
    <AdaptationSet id="0" contentType="video">
      <Representation id="0" mimeType="video/mp4" bandwidth="1200000" width="1920" height="1080">
        <SegmentTemplate timescale="90000" initialization="init.m4s" media="seg-$Number$.m4s" startNumber="1">
          <SegmentTimeline><S t="0" d="2700000" /></SegmentTimeline>
        </SegmentTemplate>
      </Representation>
    </AdaptationSet>
  </Period>
</MPD>`

	srv := NewServer(Dependencies{Version: "test"})
	srv.mediaStreamClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/static13/video/a10661/subtitles/01/1080.mpd":
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/dash+xml"}},
					Body:       io.NopCloser(strings.NewReader(mpdValid)),
					Request:    r,
				}, nil
			case "/static13/video/evil.mpd":
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/dash+xml"}},
					Body:       io.NopCloser(strings.NewReader(mpdEvil)),
					Request:    r,
				}, nil
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
			}
		}),
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	mpdURL := "https://old.tut-video.net/static13/video/a10661/subtitles/01/1080.mpd"

	// 1. Master playlist emits 1080p, 720p, and 480p (dropping 360p) with rep=<id> and jpn audio.
	resMaster, err := http.Get(ts.URL + "/api/proxy/media?mode=stream&url=" + url.QueryEscape(mpdURL))
	if err != nil {
		t.Fatal(err)
	}
	masterBytes, _ := io.ReadAll(resMaster.Body)
	_ = resMaster.Body.Close()
	masterStr := string(masterBytes)
	if resMaster.StatusCode != http.StatusOK || !strings.Contains(masterStr, "#EXT-X-VERSION:7") ||
		!strings.Contains(masterStr, "RESOLUTION=1920x1080") || !strings.Contains(masterStr, "RESOLUTION=1280x720") ||
		!strings.Contains(masterStr, "RESOLUTION=854x480") || strings.Contains(masterStr, "640x360") ||
		!strings.Contains(masterStr, "rep=0") || !strings.Contains(masterStr, "rep=hd") || !strings.Contains(masterStr, "rep=sd") ||
		!strings.Contains(masterStr, "track=audio") {
		t.Fatalf("unexpected DASH->HLS master output (status=%d):\n%s", resMaster.StatusCode, masterStr)
	}

	// 1b. Explicit rep=sd serves the 480p representation playlist.
	resSD, err := http.Get(ts.URL + "/api/proxy/media?mode=stream&track=video&rep=sd&url=" + url.QueryEscape(mpdURL))
	if err != nil {
		t.Fatal(err)
	}
	sdBytes, _ := io.ReadAll(resSD.Body)
	_ = resSD.Body.Close()
	sdStr := string(sdBytes)
	if resSD.StatusCode != http.StatusOK || !strings.Contains(sdStr, "init-sd.m4s") || !strings.Contains(sdStr, "chunk-sd-00001.m4s") {
		t.Fatalf("unexpected DASH->HLS 480p rep playlist (status=%d):\n%s", resSD.StatusCode, sdStr)
	}

	// 2. Video media playlist expands init + 3 segments (r="2").
	resVideo, err := http.Get(ts.URL + "/api/proxy/media?mode=stream&track=video&url=" + url.QueryEscape(mpdURL))
	if err != nil {
		t.Fatal(err)
	}
	videoBytes, _ := io.ReadAll(resVideo.Body)
	_ = resVideo.Body.Close()
	videoStr := string(videoBytes)
	for _, want := range []string{"#EXT-X-VERSION:7", "#EXT-X-PLAYLIST-TYPE:VOD", "init-stream0.m4s", "chunk-stream0-00001.m4s", "chunk-stream0-00002.m4s", "chunk-stream0-00003.m4s", "#EXT-X-ENDLIST"} {
		if !strings.Contains(videoStr, want) {
			t.Fatalf("video playlist missing %q:\n%s", want, videoStr)
		}
	}

	// 3. Audio media playlist expands init + 2 segments (r="1").
	resAudio, err := http.Get(ts.URL + "/api/proxy/media?mode=stream&track=audio&url=" + url.QueryEscape(mpdURL))
	if err != nil {
		t.Fatal(err)
	}
	audioBytes, _ := io.ReadAll(resAudio.Body)
	_ = resAudio.Body.Close()
	audioStr := string(audioBytes)
	for _, want := range []string{"init-stream1.m4s", "chunk-stream1-00001.m4s", "chunk-stream1-00002.m4s"} {
		if !strings.Contains(audioStr, want) {
			t.Fatalf("audio playlist missing %q:\n%s", want, audioStr)
		}
	}

	// 4. Disallowed BaseURL host in MPD is rejected with 502.
	badRes, err := http.Get(ts.URL + "/api/proxy/media?mode=stream&url=" + url.QueryEscape("https://old.tut-video.net/static13/video/evil.mpd"))
	if err != nil {
		t.Fatal(err)
	}
	_ = badRes.Body.Close()
	if badRes.StatusCode != http.StatusBadGateway {
		t.Fatalf("expected 502 for disallowed DASH BaseURL, got %d", badRes.StatusCode)
	}
}

func FuzzRewriteHLSAndDASH(f *testing.F) {
	hlsBase, _ := url.Parse("https://firsts3.ru/hls/master.m3u8")
	dashBase, _ := url.Parse("https://aksor.tv/video/manifest.mpd")

	f.Add([]byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1500000,RESOLUTION=1280x720\nseg_720.m3u8\n"))
	f.Add([]byte("#EXTM3U\n#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:4.0,\nseg0.m4s\n"))
	f.Add([]byte("#EXTM3U\n#EXTINF:4.0,\nhttp://127.0.0.1/evil.ts\n"))
	f.Add([]byte(`<?xml version="1.0"?><MPD mediaPresentationDuration="PT10S"><Period><AdaptationSet contentType="video"><Representation id="v1" bandwidth="1200000" width="1280" height="720"><SegmentTemplate timescale="1000" duration="4000" startNumber="1" initialization="init-$RepresentationID$.m4s" media="chunk-$Number$.m4s"/></Representation></AdaptationSet></Period></MPD>`))
	f.Add([]byte("<MPD><Period/></MPD>"))
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		if out, err := rewriteHLSPlaylist(data, hlsBase); err == nil {
			for line := range strings.SplitSeq(string(out), "\n") {
				trimmed := strings.TrimSpace(line)
				if trimmed == "" || strings.HasPrefix(trimmed, "#") {
					continue
				}
				if !strings.HasPrefix(trimmed, "/api/proxy/media?mode=stream&url=") {
					t.Fatalf("rewritten HLS line bypassed proxy prefix: %q", trimmed)
				}
			}
		}
		_, _ = convertDASHToHLS(data, dashBase, "")
		_, _ = convertDASHToHLS(data, dashBase, "video")
		_, _ = convertDASHToHLS(data, dashBase, "audio")
	})
}

func TestAnimeJoyMirrorMediaAllowlistAndReferer(t *testing.T) {
	t.Setenv("DUBDESK_ANIMEJOY_MIRRORS", "animejoy.ru,animejoya.ru,custom-joy.example")

	for _, raw := range []string{
		"https://animejoy.ru/video.mp4",
		"https://animejoya.ru/video.mp4",
		"https://animejoy.su/video.mp4",
		"https://ajsub.ru/video.mp4",
		"https://ajsubs.ru/video.mp4",
		"https://custom-joy.example/video.mp4",
	} {
		if _, err := validateAllowedMediaURL(raw); err != nil {
			t.Fatalf("expected %s to be allowed by media SSRF allowlist: %v", raw, err)
		}
	}

	if got := deriveMediaReferer("animejoya.ru"); got != "https://animejoya.ru/" {
		t.Fatalf("unexpected referer for animejoya.ru: %q", got)
	}
	if got := deriveMediaReferer("custom-joy.example"); got != "https://custom-joy.example/" {
		t.Fatalf("unexpected referer for custom-joy.example: %q", got)
	}
	if got := deriveMediaReferer("cdnjoyka.ru"); got != "https://otakujoy.fun/" {
		t.Fatalf("unexpected referer for cdnjoyka.ru: %q", got)
	}
}

func TestCheckVideoSourcesAvailability(t *testing.T) {
	origTransport := streamCheckHTTPClient.Transport
	t.Cleanup(func() { streamCheckHTTPClient.Transport = origTransport })

	streamCheckHTTPClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/dead.m3u8":
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Body:       io.NopCloser(strings.NewReader("not found")),
				Header:     make(http.Header),
				Request:    r,
			}, nil
		case "/html.mp4":
			h := make(http.Header)
			h.Set("Content-Type", "text/html; charset=utf-8")
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("<!doctype html><html>blocked</html>")),
				Header:     h,
				Request:    r,
			}, nil
		case "/ok.m3u8":
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("#EXTM3U\n#EXT-X-VERSION:3\n")),
				Header:     make(http.Header),
				Request:    r,
			}, nil
		default:
			return &http.Response{
				StatusCode: http.StatusPartialContent,
				Body:       io.NopCloser(strings.NewReader("mp4bytes")),
				Header:     make(http.Header),
				Request:    r,
			}, nil
		}
	})

	srv := &Server{}
	sources := []catalog.OnlineVideoSource{
		{ID: "dead", StreamURL: "https://ru.yummyani.me/dead.m3u8", StreamType: "hls"},
		{ID: "html", StreamURL: "https://anisub.tv/html.mp4", StreamType: "mp4"},
		{ID: "blocked", StreamURL: "http://127.0.0.1/bad.mp4", StreamType: "mp4"},
		{ID: "ok-hls", StreamURL: "https://ru.yummyani.me/ok.m3u8", StreamType: "hls"},
		{ID: "ok-mp4", StreamURL: "https://yummyanime.tv/ok.mp4", StreamType: "mp4"},
	}

	got := srv.checkVideoSourcesAvailability(context.Background(), sources)
	if len(got) != 5 {
		t.Fatalf("expected 5 sources, got %d", len(got))
	}
	if got[0].ID != "ok-hls" || got[0].Availability != videoAvailabilityAvailable {
		t.Fatalf("expected ok-hls first and available, got %+v", got[0])
	}
	if got[1].ID != "ok-mp4" || got[1].Availability != videoAvailabilityAvailable {
		t.Fatalf("expected ok-mp4 second and available, got %+v", got[1])
	}
	if got[2].ID != "dead" || got[2].Availability != videoAvailabilityUnavailable || got[2].AvailabilityError != "HTTP 404" {
		t.Fatalf("expected dead unavailable with HTTP 404, got %+v", got[2])
	}
	if got[3].ID != "html" || got[3].Availability != videoAvailabilityUnavailable || got[3].AvailabilityError != "HTML вместо потока" {
		t.Fatalf("expected html unavailable with HTML error, got %+v", got[3])
	}
	if got[4].ID != "blocked" || got[4].Availability != videoAvailabilityUnavailable || got[4].AvailabilityError != "URL не разрешён" {
		t.Fatalf("expected blocked unavailable, got %+v", got[4])
	}

	// Second non-forced check should reuse the 2-minute availability cache for the already-probed streams.
	var cachedHits int
	streamCheckHTTPClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		cachedHits++
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("#EXTM3U\n#EXT-X-VERSION:3\n")),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})
	rechecked := srv.checkVideoSourcesAvailabilityOpts(context.Background(), []catalog.OnlineVideoSource{
		{ID: "ok-hls", StreamURL: "https://ru.yummyani.me/ok.m3u8", StreamType: "hls"},
	}, 6, 1800*time.Millisecond, false)
	if rechecked[0].Availability != videoAvailabilityAvailable || cachedHits != 0 {
		t.Fatalf("expected cached availability with 0 HTTP hits, got status=%q hits=%d", rechecked[0].Availability, cachedHits)
	}
	// Force refresh must bypass cache and probe again.
	_ = srv.checkVideoSourcesAvailabilityOpts(context.Background(), []catalog.OnlineVideoSource{
		{ID: "ok-hls", StreamURL: "https://ru.yummyani.me/ok.m3u8", StreamType: "hls"},
	}, 6, 1800*time.Millisecond, true)
	if cachedHits != 1 {
		t.Fatalf("expected forceRefresh to trigger 1 HTTP probe, got %d", cachedHits)
	}
}

func TestExtractEpisodeCharactersFromSubtitles(t *testing.T) {
	ass := strings.Join([]string{
		"[Script Info]",
		"ScriptType: v4.00+",
		"[Events]",
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
		"Dialogue: 0,0:00:01.00,0:00:02.00,Default,Фрирен,0,0,0,,Пошли дальше.",
		"Dialogue: 0,0:00:02.00,0:00:03.00,Default,Фрирен,0,0,0,,Это гримуар.",
		"Dialogue: 0,0:00:03.00,0:00:04.00,Default,Ферн,0,0,0,,Госпожа Фрирен!",
		"Dialogue: 0,0:00:04.00,0:00:05.00,Default,Аура,0,0,0,,Склонитесь передо мной.",
		"Dialogue: 0,0:00:05.00,0:00:06.00,Default,Стражник 1,0,0,0,,Стой!",
	}, "\n")
	parsed, err := subtitles.Parse([]byte(ass), "auto")
	if err != nil {
		t.Fatalf("parse ASS: %v", err)
	}
	catalogCast := []catalog.CatalogCharacter{
		{ID: "c1", Name: "Фрирен", Role: "Main", Gender: "female", Avatar: "https://ex/frieren.jpg", Aliases: []string{"Frieren"}},
		{ID: "c2", Name: "Ферн", Role: "Main", Gender: "female", Avatar: "https://ex/fern.jpg"},
		{ID: "c3", Name: "Химмель", Role: "Main", Gender: "male", Avatar: "https://ex/himmel.jpg"},
	}

	got := extractEpisodeCharactersFromSubtitles(parsed, catalogCast)
	if len(got) != 3 {
		t.Fatalf("expected 3 episode characters (Фрирен, Ферн, Аура; excluding Химмель & generic Стражник 1), got %d: %+v", len(got), got)
	}
	if got[0].Name != "Фрирен" || got[0].Avatar != "https://ex/frieren.jpg" {
		t.Fatalf("expected Фрирен first with catalog avatar, got %+v", got[0])
	}
	if got[1].Name != "Аура" || got[2].Name != "Ферн" {
		t.Fatalf("unexpected episode characters order/names: %+v", got)
	}
}

func TestValidateDiscordWebhookURL(t *testing.T) {
	valid := []struct {
		raw      string
		wantHost string
		wantQ    string
	}{
		{"https://discord.com/api/webhooks/123456789012345678/test_tok_123456", "discord.com", "wait=true"},
		{"https://discordapp.com/api/webhooks/123456789012345678/test_tok_123456", "discordapp.com", "wait=true"},
		{"https://ptb.discord.com/api/v10/webhooks/123456789012345678/test_tok_123456", "ptb.discord.com", "wait=true"},
		{"https://canary.discord.com/api/webhooks/123456789012345678/test_tok_123456?thread_id=987654321098765432&wait=false", "canary.discord.com", "thread_id=987654321098765432&wait=true"},
	}
	for _, tc := range valid {
		u, err := validateDiscordWebhookURL(tc.raw)
		if err != nil {
			t.Fatalf("expected valid webhook URL %q, got error: %v", tc.raw, err)
		}
		if u.Host != tc.wantHost || u.RawQuery != tc.wantQ {
			t.Fatalf("unexpected canonical URL for %q: host=%q query=%q", tc.raw, u.Host, u.RawQuery)
		}
	}

	invalid := []string{
		"",
		"http://discord.com/api/webhooks/123456789012345678/test_tok_123456",
		"https://evil.example/api/webhooks/123456789012345678/test_tok_123456",
		"https://evil.discord.com/api/webhooks/123456789012345678/test_tok_123456",
		"https://127.0.0.1/api/webhooks/123456789012345678/test_tok_123456",
		"https://localhost/api/webhooks/123456789012345678/test_tok_123456",
		"https://discord.com:8443/api/webhooks/123456789012345678/test_tok_123456",
		"https://user@discord.com/api/webhooks/123456789012345678/test_tok_123456",
		"https://discord.com/api/webhooks/123456789012345678/test_tok_123456#frag",
		"https://discord.com/api/webhooks/123456789012345678/test_tok_123456/extra",
		"https://discord.com/api/webhooks/123456789012345678/..%2Fadmin",
		"https://discord.com/api/webhooks/123456789012345678/test_tok_123456?avatar_url=https://evil.test",
		"https://discord.com/api/webhooks/123456789012345678/test_tok_123456?thread_id=notanid",
	}
	for _, raw := range invalid {
		if _, err := validateDiscordWebhookURL(raw); err == nil {
			t.Fatalf("expected webhook URL %q to be rejected", raw)
		}
	}
}

func TestHandleDiscordWebhookRelay(t *testing.T) {
	pngSample := []byte{
		0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n',
		0, 0, 0, 13, 'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0,
	}

	var mu sync.Mutex
	var gotPayload string
	var gotFileBytes []byte
	var gotFileName string
	var gotFileCT string

	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "redirect_tok"):
			http.Redirect(w, r, "https://evil.example/leak", http.StatusFound)
			return
		case strings.Contains(r.URL.Path, "missing_tok"):
			http.Error(w, "unknown webhook", http.StatusNotFound)
			return
		default:
			if err := r.ParseMultipartForm(4 << 20); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			f, hdr, err := r.FormFile("files[0]")
			if err != nil {
				http.Error(w, "missing files[0]", http.StatusBadRequest)
				return
			}
			defer func() { _ = f.Close() }()
			fb, _ := io.ReadAll(f)
			mu.Lock()
			gotPayload = r.FormValue("payload_json")
			gotFileBytes = fb
			gotFileName = hdr.Filename
			gotFileCT = hdr.Header.Get("Content-Type")
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":"1"}`))
		}
	}))
	defer upstream.Close()

	srv := NewServer(Dependencies{Version: "test"})
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // test-only self-signed TLS server
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, upstream.Listener.Addr().String())
		},
	}
	srv.discordWebhookClient.Transport = tr

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	postForm := func(webhookURL, content, filename string, fileBytes []byte) (int, string) {
		t.Helper()
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("webhook_url", webhookURL)
		if content != "" {
			_ = mw.WriteField("content", content)
		}
		_ = mw.WriteField("username", "DubDesk Test")
		if fileBytes != nil {
			fw, err := mw.CreateFormFile("file", filename)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = fw.Write(fileBytes)
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/integrations/discord/webhook", &buf)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", mw.FormDataContentType())
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}

	// 1. Valid PNG + content + username succeeds and forwards payload_json + files[0].
	code, body := postForm(
		"https://discord.com/api/webhooks/123456789012345678/valid_tok_123456",
		"Роли серии",
		"../evil path/cast?.png",
		pngSample,
	)
	if code != http.StatusOK || !strings.Contains(body, `"ok":true`) {
		t.Fatalf("expected 200 ok, got %d: %s", code, body)
	}
	mu.Lock()
	var parsedPayload struct {
		Username string `json:"username"`
		Content  string `json:"content"`
	}
	_ = json.Unmarshal([]byte(gotPayload), &parsedPayload)
	if parsedPayload.Username != "DubDesk Test" || parsedPayload.Content != "Роли серии" {
		mu.Unlock()
		t.Fatalf("unexpected payload_json: %q", gotPayload)
	}
	if !bytes.Equal(gotFileBytes, pngSample) || gotFileCT != "image/png" || gotFileName != "cast.png" {
		mu.Unlock()
		t.Fatalf("unexpected forwarded file: name=%q ct=%q len=%d", gotFileName, gotFileCT, len(gotFileBytes))
	}
	mu.Unlock()

	// 2. Non-image upload returns 400.
	code, _ = postForm(
		"https://discord.com/api/webhooks/123456789012345678/valid_tok_123456",
		"",
		"notes.txt",
		[]byte("hello plain text"),
	)
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-image upload, got %d", code)
	}

	// 3. Invalid webhook URL returns 400.
	code, _ = postForm(
		"https://evil.example/api/webhooks/123456789012345678/valid_tok_123456",
		"",
		"cast.png",
		pngSample,
	)
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 for disallowed webhook host, got %d", code)
	}

	// 4. Upstream redirect is rejected (502).
	code, body = postForm(
		"https://discord.com/api/webhooks/123456789012345678/redirect_tok_123",
		"",
		"cast.png",
		pngSample,
	)
	if code != http.StatusBadGateway {
		t.Fatalf("expected 502 when upstream redirects, got %d: %s", code, body)
	}
	if strings.Contains(body, "redirect_tok_123") {
		t.Fatalf("error body must not leak webhook token: %s", body)
	}

	// 5. Upstream 404 returns 400 and never leaks the token string.
	code, body = postForm(
		"https://discord.com/api/webhooks/123456789012345678/missing_tok_123",
		"",
		"cast.png",
		pngSample,
	)
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 for upstream 404, got %d: %s", code, body)
	}
	if strings.Contains(body, "missing_tok_123") {
		t.Fatalf("error body must not leak webhook token: %s", body)
	}
}

func TestCharacterVoiceSampleOnlineDASHRefererAndQueryToken(t *testing.T) {
	ffmpegPath, ffprobePath := media.NewDetector("", "").ResolvePaths()
	if ffmpegPath == "" || ffprobePath == "" {
		if os.Getenv("DUBDESK_REQUIRE_FFMPEG") == "1" {
			t.Fatal("DUBDESK_REQUIRE_FFMPEG=1 but ffmpeg/ffprobe not found")
		}
		t.Skip("ffmpeg/ffprobe unavailable; skipping DASH voice sample regression test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	tmp := t.TempDir()
	segDir := filepath.Join(tmp, "dash_segs")
	if err := os.MkdirAll(segDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gen := exec.CommandContext(ctx, ffmpegPath,
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=4",
		"-c:a", "aac", "-b:a", "96k",
		"-f", "hls", "-hls_time", "4", "-hls_playlist_type", "vod",
		"-hls_segment_type", "fmp4",
		"-hls_fmp4_init_filename", "init-stream1.m4s",
		"-hls_segment_filename", filepath.Join(segDir, "chunk-stream1-%05d.m4s"),
		filepath.Join(segDir, "index.m3u8"),
	)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("failed generating fMP4 audio segment: %v (%s)", err, string(out))
	}
	initBytes, err := os.ReadFile(filepath.Join(segDir, "init-stream1.m4s"))
	if err != nil {
		t.Fatal(err)
	}
	segBytes, err := os.ReadFile(filepath.Join(segDir, "chunk-stream1-00001.m4s"))
	if err != nil {
		t.Fatal(err)
	}

	const mpdURL = "https://old.tut-video.net/static13/video/test/1080.mpd"
	mpdBody := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<MPD mediaPresentationDuration="PT4S">
  <Period>
    <AdaptationSet contentType="video" mimeType="video/mp4">
      <Representation id="0" width="1920" height="1080" bandwidth="2000000">
        <SegmentTemplate timescale="1000" duration="4000" startNumber="1" initialization="init-stream0.m4s?tok=vinit" media="chunk-stream0-$Number%05d$.m4s?tok=vseg"/>
      </Representation>
    </AdaptationSet>
    <AdaptationSet contentType="audio" mimeType="audio/mp4" lang="jpn">
      <Representation id="1" codecs="mp4a.40.2" bandwidth="128000">
        <SegmentTemplate timescale="1000" duration="4000" startNumber="1" initialization="init-stream1.m4s?tok=init1" media="chunk-stream1-$Number%05d$.m4s?tok=seg1"/>
      </Representation>
    </AdaptationSet>
  </Period>
</MPD>`)

	var mu sync.Mutex
	seenMPD := false
	seenSeg := false
	db, err := store.Open(ctx, filepath.Join(tmp, "dubdesk.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	pfs, err := store.NewProjectFS(tmp)
	if err != nil {
		t.Fatal(err)
	}
	sup := proc.NewSupervisor()
	defer func() { _ = sup.Shutdown(context.Background()) }()
	me := media.NewDetector(ffmpegPath, ffprobePath)
	me.SetDataDir(tmp)

	srv := NewServer(Dependencies{
		Version:    "test",
		DataDir:    tmp,
		DB:         db,
		ProjectFS:  pfs,
		Supervisor: sup,
		MediaEnv:   me,
	})
	srv.mediaStreamClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Referer") != "https://player.aksor.tv/" || r.Header.Get("User-Agent") != proxyBrowserUserAgent {
				return &http.Response{
					StatusCode: http.StatusForbidden,
					Header:     http.Header{"Content-Type": {"text/plain"}},
					Body:       io.NopCloser(strings.NewReader("missing referer or user-agent")),
					Request:    r,
				}, nil
			}
			switch r.URL.Path {
			case "/static13/video/test/1080.mpd":
				mu.Lock()
				seenMPD = true
				mu.Unlock()
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"application/dash+xml"}},
					Body:       io.NopCloser(bytes.NewReader(mpdBody)),
					Request:    r,
				}, nil
			case "/static13/video/test/init-stream1.m4s":
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"audio/mp4"}},
					Body:       io.NopCloser(bytes.NewReader(initBytes)),
					Request:    r,
				}, nil
			case "/static13/video/test/chunk-stream1-00001.m4s":
				mu.Lock()
				seenSeg = true
				mu.Unlock()
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"audio/mp4"}},
					Body:       io.NopCloser(bytes.NewReader(segBytes)),
					Request:    r,
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Header:     http.Header{"Content-Type": {"text/plain"}},
					Body:       io.NopCloser(strings.NewReader("not found: " + r.URL.String())),
					Request:    r,
				}, nil
			}
		}),
	}

	if _, err := pfs.EnsureLayout("dash_test"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.WriteQ.CreateProject(ctx, sqlc.CreateProjectParams{
		ID: "proj-dash", Slug: "dash_test", FolderName: "dash_test", TitleRu: "DASH Test",
		FpsNum: 24000, FpsDen: 1001, DurationMs: 10000, CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.WriteQ.CreateCharacter(ctx, sqlc.CreateCharacterParams{
		ID: "char-1", ProjectID: "proj-dash", Name: "Фрирен", Role: "Main", Gender: "female", AliasesJson: "[]",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.WriteQ.CreateCue(ctx, sqlc.CreateCueParams{
		ID: "cue-1", ProjectID: "proj-dash", StartMs: 500, EndMs: 3000,
		Text: "Тестовая реплика из DASH потока", Status: "pending",
		CharacterID: sql.NullString{String: "char-1", Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.WriteQ.CreateMediaAsset(ctx, sqlc.CreateMediaAssetParams{
		ID: "media-dash", ProjectID: "proj-dash", Kind: "online_stream",
		RelPath: mpdURL, CodecInfoJson: `{"kind":"hls"}`, CreatedAt: 10,
	}); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	res, err := http.Get(ts.URL + "/api/projects/proj-dash/characters/char-1/voice-sample?index=0")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for DASH voice sample, got %d: %s", res.StatusCode, string(body))
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "audio/mp4") {
		t.Fatalf("expected audio/mp4, got %q", ct)
	}
	if len(body) < 256 {
		t.Fatalf("expected valid m4a payload >= 256 bytes, got %d", len(body))
	}
	mu.Lock()
	okMPD, okSeg := seenMPD, seenSeg
	mu.Unlock()
	if !okMPD || !okSeg {
		t.Fatalf("expected MPD and segment fetched with Referer header, seenMPD=%v seenSeg=%v", okMPD, okSeg)
	}
}
