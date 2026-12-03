package api_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/dubdesk/dubdesk-studio/backend/internal/ai"
	"github.com/dubdesk/dubdesk-studio/backend/internal/api"
	"github.com/dubdesk/dubdesk-studio/backend/internal/audio"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
	"github.com/dubdesk/dubdesk-studio/backend/internal/media"
	"github.com/dubdesk/dubdesk-studio/backend/internal/proc"
	"github.com/dubdesk/dubdesk-studio/backend/internal/room"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store"
)

func newTestServer(t *testing.T) (*api.Server, *store.DB, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	tmp := t.TempDir()

	db, err := store.Open(ctx, filepath.Join(tmp, "dubdesk.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	pfs, err := store.NewProjectFS(tmp)
	if err != nil {
		t.Fatal(err)
	}
	sup := proc.NewSupervisor()
	me := media.NewDetector("", "")
	me.SetDataDir(tmp)
	hub := room.NewHub(ctx)

	srv := api.NewServer(api.Dependencies{
		Version:     "test",
		DataDir:     tmp,
		ListenAddr:  "127.0.0.1:8080",
		LANURLs:     []string{"http://192.168.1.50:8080"},
		DB:          db,
		ProjectFS:   pfs,
		Supervisor:  sup,
		MediaEnv:    me,
		HLS:         media.NewHLSManager(sup, ""),
		RenderQueue: media.NewRenderQueue(sup, ""),
		Chunks:      audio.NewDiskChunkStore(pfs, ""),
		Catalog:     catalog.NewService(catalog.NewCache(db), catalog.NewHostLimiter()),
		AI:          ai.NewClient("http://127.0.0.1:1"),
		RoomHub:     hub,
	})

	cleanup := func() {
		cancel()
		srv.CloseMPVAll(context.Background())
		_ = db.Close()
	}
	return srv, db, cleanup
}

func TestEndToEndAPIWorkflow(t *testing.T) {
	srv, _, cleanup := newTestServer(t)
	defer cleanup()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Verify OpenAPI 3.1 endpoint
	res, err := http.Get(ts.URL + "/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /openapi.json, got %d", res.StatusCode)
	}
	var openapi map[string]any
	if err := json.NewDecoder(res.Body).Decode(&openapi); err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if !strings.HasPrefix(openapi["openapi"].(string), "3.1") {
		t.Fatalf("expected OpenAPI 3.1, got %v", openapi["openapi"])
	}

	// 2. Verify COOP/COEP headers, health check, and FFmpeg configure
	hRes, err := http.Get(ts.URL + "/api/system/health")
	if err != nil {
		t.Fatal(err)
	}
	var healthBody struct {
		Status  string   `json:"status"`
		LANURLs []string `json:"lan_urls"`
	}
	if err := json.NewDecoder(hRes.Body).Decode(&healthBody); err != nil {
		t.Fatal(err)
	}
	_ = hRes.Body.Close()
	if hRes.Header.Get("Cross-Origin-Opener-Policy") != "same-origin" {
		t.Fatalf("missing COOP header: %v", hRes.Header)
	}
	if healthBody.Status != "ok" || len(healthBody.LANURLs) != 1 || healthBody.LANURLs[0] != "http://192.168.1.50:8080" {
		t.Fatalf("unexpected health body: %+v", healthBody)
	}

	binDir := t.TempDir()
	ffName, fpName := "ffmpeg", "ffprobe"
	if runtime.GOOS == "windows" {
		ffName, fpName = "ffmpeg.exe", "ffprobe.exe"
	}
	if err := os.WriteFile(filepath.Join(binDir, ffName), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, fpName), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPayload, _ := json.Marshal(map[string]any{"ffmpeg_path": binDir})
	cfgRes, err := http.Post(ts.URL+"/api/system/ffmpeg/configure", "application/json", bytes.NewReader(cfgPayload))
	if err != nil {
		t.Fatal(err)
	}
	var cfgOut media.EnvStatus
	if err := json.NewDecoder(cfgRes.Body).Decode(&cfgOut); err != nil {
		t.Fatal(err)
	}
	_ = cfgRes.Body.Close()
	if cfgRes.StatusCode != http.StatusOK || !cfgOut.Available || cfgOut.Source != "settings" {
		t.Fatalf("unexpected configure-ffmpeg result (status=%d): %+v", cfgRes.StatusCode, cfgOut)
	}

	// 3. Seed demo project
	demoRes, err := http.Post(ts.URL+"/api/projects/demo", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	if demoRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for demo seed, got %d", demoRes.StatusCode)
	}
	var snap api.ProjectSnapshotDTO
	if err := json.NewDecoder(demoRes.Body).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	_ = demoRes.Body.Close()
	if len(snap.Cues) != 14 || len(snap.Actors) != 3 || len(snap.SubtitleStyles) != 4 {
		t.Fatalf("unexpected demo snapshot counts: cues=%d actors=%d styles=%d", len(snap.Cues), len(snap.Actors), len(snap.SubtitleStyles))
	}

	pid := snap.Project.ID

	// 4. Casting workload + AutoBalance
	wlRes, err := http.Get(ts.URL + "/api/projects/" + pid + "/casting/workload")
	if err != nil {
		t.Fatal(err)
	}
	if wlRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for workload, got %d", wlRes.StatusCode)
	}
	_ = wlRes.Body.Close()

	// 5. Subtitle ASS & RPP/OTIO exports
	rppRes, err := http.Get(ts.URL + "/api/projects/" + pid + "/export/rpp")
	if err != nil {
		t.Fatal(err)
	}
	if rppRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for RPP export, got %d", rppRes.StatusCode)
	}
	_ = rppRes.Body.Close()

	otioRes, err := http.Get(ts.URL + "/api/projects/" + pid + "/export/otio")
	if err != nil {
		t.Fatal(err)
	}
	if otioRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for OTIO export, got %d", otioRes.StatusCode)
	}
	_ = otioRes.Body.Close()

	// 6. Double-Ender session -> chunk upload -> finalize -> peaks -> Range audio stream
	sessReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/projects/"+pid+"/sessions", strings.NewReader(`{"anchor_media_ms":1000}`))
	sessReq.Header.Set("Content-Type", "application/json")
	sessRes, err := http.DefaultClient.Do(sessReq)
	if err != nil {
		t.Fatal(err)
	}
	var sessOut struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(sessRes.Body).Decode(&sessOut)
	_ = sessRes.Body.Close()
	if sessOut.ID == "" {
		t.Fatal("expected session id")
	}

	var pcmBuf bytes.Buffer
	for range 4800 {
		_ = binary.Write(&pcmBuf, binary.LittleEndian, float32(0.25))
	}
	putReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/sessions/"+sessOut.ID+"/participants/"+snap.Actors[0].ID+"/chunks/0?sampleRate=48000&channels=1&mediaPositionAtChunkMs=1000", bytes.NewReader(pcmBuf.Bytes()))
	putRes, err := http.DefaultClient.Do(putReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = putRes.Body.Close()
	if putRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for chunk put, got %d", putRes.StatusCode)
	}

	finRes, err := http.Post(ts.URL+"/api/sessions/"+sessOut.ID+"/finalize", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var finOut struct {
		Tracks []api.AudioTrackDTO `json:"tracks"`
	}
	_ = json.NewDecoder(finRes.Body).Decode(&finOut)
	_ = finRes.Body.Close()
	if len(finOut.Tracks) != 1 || finOut.Tracks[0].PeaksRelPath == "" {
		t.Fatalf("expected 1 finalized track with peaks, got %+v", finOut)
	}

	peaksRes, err := http.Get(ts.URL + "/api/projects/" + pid + "/peaks?path=" + finOut.Tracks[0].PeaksRelPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = peaksRes.Body.Close()
	if peaksRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for .peaks, got %d", peaksRes.StatusCode)
	}

	rangeReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/projects/"+pid+"/audio/stream?path="+finOut.Tracks[0].WAVRelPath, nil)
	rangeReq.Header.Set("Range", "bytes=0-43")
	rangeRes, err := http.DefaultClient.Do(rangeReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = rangeRes.Body.Close()
	if rangeRes.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content for WAV range request, got %d", rangeRes.StatusCode)
	}

	// 7. Image proxy SSRF guard
	for _, badURL := range []string{
		"http://shikimori.io/test.jpg",
		"https://127.0.0.1/secret.jpg",
		"https://evil.example.com/x.png",
	} {
		pr, err := http.Get(ts.URL + "/api/proxy/image?url=" + badURL)
		if err != nil {
			t.Fatal(err)
		}
		_ = pr.Body.Close()
		if pr.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 SSRF block for %s, got %d", badURL, pr.StatusCode)
		}
	}

	// 8. WebSocket room handshake
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/rooms/" + pid + "?name=Director&role=host"
	conn, _, err := websocket.Dial(context.Background(), wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, msgBytes, err := conn.Read(context.Background())
	_ = conn.CloseNow()
	if err != nil || !strings.Contains(string(msgBytes), "anchor_state") {
		t.Fatalf("expected initial anchor_state WS message, err=%v msg=%s", err, string(msgBytes))
	}
}
