package api_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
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
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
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
	if len(snap.Cues) != 14 || len(snap.Actors) != 3 || len(snap.SubtitleStyles) != len(subtitles.BuiltinPresets()) {
		t.Fatalf("unexpected demo snapshot counts: cues=%d actors=%d styles=%d", len(snap.Cues), len(snap.Actors), len(snap.SubtitleStyles))
	}
	var activeStyle *api.SubtitleStyleRecordDTO
	for i := range snap.SubtitleStyles {
		if snap.SubtitleStyles[i].IsActive {
			activeStyle = &snap.SubtitleStyles[i]
			break
		}
	}
	if activeStyle == nil {
		t.Fatal("expected an active builtin subtitle style in demo snapshot")
	}
	if activeStyle.ID != snap.Project.ID+"-preset-default" || activeStyle.Name != "По умолчанию" || !activeStyle.IsBuiltin || !activeStyle.IsActive {
		t.Fatalf("unexpected active default subtitle style metadata: %+v", *activeStyle)
	}
	if activeStyle.Style.FontFamily != "Montserrat" || activeStyle.Style.FontSize != 31 || activeStyle.Style.TextColor != "#deddda" ||
		activeStyle.Style.BgMode != "box" || activeStyle.Style.BgOpacity != 0.9 || activeStyle.Style.ShowSpeakerName || activeStyle.Style.ShadowEnabled {
		t.Fatalf("unexpected active default subtitle style fields: %+v", activeStyle.Style)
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
	conn, wsResp, err := websocket.Dial(context.Background(), wsURL, nil)
	if wsResp != nil && wsResp.Body != nil {
		_ = wsResp.Body.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	_, msgBytes, err := conn.Read(context.Background())
	_ = conn.CloseNow()
	if err != nil || !strings.Contains(string(msgBytes), "anchor_state") {
		t.Fatalf("expected initial anchor_state WS message, err=%v msg=%s", err, string(msgBytes))
	}

	// 9. Media proxy SSRF guard
	for _, badMedia := range []string{
		"http://firsts3.ru/x.mp4",
		"https://archive.org/x.mp4",
		"https://127.0.0.1/x.mp4",
		"https://evil.example.com/x.mp4",
	} {
		mr, err := http.Get(ts.URL + "/api/proxy/media?url=" + badMedia)
		if err != nil {
			t.Fatal(err)
		}
		_ = mr.Body.Close()
		if mr.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 media SSRF block for %s, got %d", badMedia, mr.StatusCode)
		}
	}

	// 10. Batch characters import with deduplication & gender classification
	batchBody := `{"characters":[
		{"name":"Spike Spiegel","role":"Main","gender":"male"},
		{"name":"Ed Wong","role":"Supporting","aliases":["Radical Edward"]}
	]}`
	batchRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/characters/batch", "application/json", strings.NewReader(batchBody))
	if err != nil {
		t.Fatal(err)
	}
	var batchOut struct {
		Characters []api.CharacterDTO `json:"characters"`
	}
	_ = json.NewDecoder(batchRes.Body).Decode(&batchOut)
	_ = batchRes.Body.Close()
	if batchRes.StatusCode != http.StatusOK || len(batchOut.Characters) != len(snap.Characters)+1 {
		t.Fatalf("expected deduplicated batch import (+1), status=%d chars=%d", batchRes.StatusCode, len(batchOut.Characters))
	}

	clsRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/casting/classify-genders", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var clsOut struct {
		Characters   []api.CharacterDTO `json:"characters"`
		MaleCount    int                `json:"male_count"`
		FemaleCount  int                `json:"female_count"`
		NeutralCount int                `json:"neutral_count"`
	}
	_ = json.NewDecoder(clsRes.Body).Decode(&clsOut)
	_ = clsRes.Body.Close()
	if clsRes.StatusCode != http.StatusOK || clsOut.MaleCount+clsOut.FemaleCount+clsOut.NeutralCount != len(clsOut.Characters) {
		t.Fatalf("unexpected classify-genders response: status=%d out=%+v", clsRes.StatusCode, clsOut)
	}

	// 11. Cue shift & swap languages
	origFirstStart := snap.Cues[0].StartMs
	origFirstText := snap.Cues[0].Text
	origFirstSec := snap.Cues[0].SecondaryText

	shiftRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/cues/shift", "application/json", strings.NewReader(`{"delta_ms":500}`))
	if err != nil {
		t.Fatal(err)
	}
	var shiftedSnap api.ProjectSnapshotDTO
	_ = json.NewDecoder(shiftRes.Body).Decode(&shiftedSnap)
	_ = shiftRes.Body.Close()
	if shiftRes.StatusCode != http.StatusOK || shiftedSnap.Cues[0].StartMs != origFirstStart+500 {
		t.Fatalf("expected shifted start +500ms, got status=%d start=%d", shiftRes.StatusCode, shiftedSnap.Cues[0].StartMs)
	}

	swapRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/cues/swap-languages", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var swappedSnap api.ProjectSnapshotDTO
	_ = json.NewDecoder(swapRes.Body).Decode(&swappedSnap)
	_ = swapRes.Body.Close()
	if swapRes.StatusCode != http.StatusOK || swappedSnap.Cues[0].Text != origFirstSec || swappedSnap.Cues[0].SecondaryText != origFirstText {
		t.Fatalf("expected swapped cue text/secondary_text, got status=%d", swapRes.StatusCode)
	}

	// 12. Subtitle style delete protection (builtin vs custom)
	builtinID := snap.SubtitleStyles[0].ID
	delBuiltinReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/subtitle-styles/"+builtinID, nil)
	delBuiltinRes, err := http.DefaultClient.Do(delBuiltinReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = delBuiltinRes.Body.Close()
	if delBuiltinRes.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when deleting builtin subtitle style, got %d", delBuiltinRes.StatusCode)
	}

	createStylePayload := map[string]any{
		"name":  "Test Custom Style",
		"style": snap.SubtitleStyles[0].Style,
	}
	styleBytes, _ := json.Marshal(createStylePayload)
	csRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/subtitle-styles", "application/json", bytes.NewReader(styleBytes))
	if err != nil {
		t.Fatal(err)
	}
	var createdStyle api.SubtitleStyleRecordDTO
	_ = json.NewDecoder(csRes.Body).Decode(&createdStyle)
	_ = csRes.Body.Close()
	delCustomReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/subtitle-styles/"+createdStyle.ID, nil)
	delCustomRes, err := http.DefaultClient.Do(delCustomReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = delCustomRes.Body.Close()
	if delCustomRes.StatusCode != http.StatusNoContent && delCustomRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200/204 deleting custom style, got %d", delCustomRes.StatusCode)
	}

	// 13. Cue voice take multipart WAV upload & deletion
	cueID := snap.Cues[0].ID
	takeWavPath := filepath.Join(t.TempDir(), "take1.wav")
	if _, err := audio.WritePCM16WAV(takeWavPath, 48000, 1, func(w io.Writer) (int, error) {
		var sample [2]byte
		binary.LittleEndian.PutUint16(sample[:], uint16(1200))
		for range 4800 {
			if _, err := w.Write(sample[:]); err != nil {
				return 0, err
			}
		}
		return 4800, nil
	}); err != nil {
		t.Fatal(err)
	}
	wavBytes, err := os.ReadFile(takeWavPath)
	if err != nil {
		t.Fatal(err)
	}
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("actor_id", snap.Actors[0].ID)
	fw, _ := mw.CreateFormFile("file", "take1.wav")
	_, _ = fw.Write(wavBytes)
	_ = mw.Close()

	takeUpRes, err := http.Post(ts.URL+"/api/cues/"+cueID+"/takes", mw.FormDataContentType(), &mpBuf)
	if err != nil {
		t.Fatal(err)
	}
	var cueWithTake api.CueDTO
	_ = json.NewDecoder(takeUpRes.Body).Decode(&cueWithTake)
	_ = takeUpRes.Body.Close()
	if takeUpRes.StatusCode != http.StatusOK || len(cueWithTake.Takes) != 1 || cueWithTake.ActiveTakeID != cueWithTake.Takes[0].ID {
		t.Fatalf("expected uploaded take active on cue, status=%d cue=%+v", takeUpRes.StatusCode, cueWithTake)
	}

	delTakeReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/cues/"+cueID+"/takes/"+cueWithTake.Takes[0].ID, nil)
	delTakeRes, err := http.DefaultClient.Do(delTakeReq)
	if err != nil {
		t.Fatal(err)
	}
	var cueAfterDel api.CueDTO
	_ = json.NewDecoder(delTakeRes.Body).Decode(&cueAfterDel)
	_ = delTakeRes.Body.Close()
	if delTakeRes.StatusCode != http.StatusOK || len(cueAfterDel.Takes) != 0 || cueAfterDel.ActiveTakeID != "" {
		t.Fatalf("expected empty takes after delete, status=%d cue=%+v", delTakeRes.StatusCode, cueAfterDel)
	}
}

func TestAttachOnlineMediaMetadataPersistence(t *testing.T) {
	srv, _, cleanup := newTestServer(t)
	defer cleanup()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	createPayload := map[string]any{
		"title_ru": "Тестовое аниме",
		"title_en": "Test Anime",
	}
	createBytes, _ := json.Marshal(createPayload)
	cRes, err := http.Post(ts.URL+"/api/projects", "application/json", bytes.NewReader(createBytes))
	if err != nil {
		t.Fatal(err)
	}
	var createdSnap api.ProjectSnapshotDTO
	if err := json.NewDecoder(cRes.Body).Decode(&createdSnap); err != nil {
		t.Fatal(err)
	}
	_ = cRes.Body.Close()
	if cRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 creating project, got %d", cRes.StatusCode)
	}
	pid := createdSnap.Project.ID

	attachPayload := map[string]any{
		"url":            "https://example.com/episode1.mp4",
		"kind":           "mp4",
		"label":          "AniSub.tv · E01 (1080p)",
		"proxy_required": true,
		"duration_ms":    1440000,
	}
	attachBytes, _ := json.Marshal(attachPayload)
	aRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/media/attach-url", "application/json", bytes.NewReader(attachBytes))
	if err != nil {
		t.Fatal(err)
	}
	var asset api.MediaAssetDTO
	if err := json.NewDecoder(aRes.Body).Decode(&asset); err != nil {
		t.Fatal(err)
	}
	_ = aRes.Body.Close()
	if aRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 attaching online media, got %d", aRes.StatusCode)
	}

	var meta map[string]any
	if err := json.Unmarshal([]byte(asset.CodecInfoJSON), &meta); err != nil {
		t.Fatalf("expected valid codec_info_json, got %q: %v", asset.CodecInfoJSON, err)
	}
	if meta["label"] != "AniSub.tv · E01 (1080p)" {
		t.Fatalf("expected persisted label, got %v", meta["label"])
	}
	if meta["proxy_required"] != true {
		t.Fatalf("expected persisted proxy_required=true, got %v", meta["proxy_required"])
	}

	gRes, err := http.Get(ts.URL + "/api/projects/" + pid)
	if err != nil {
		t.Fatal(err)
	}
	var snap api.ProjectSnapshotDTO
	if err := json.NewDecoder(gRes.Body).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	_ = gRes.Body.Close()
	if gRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 fetching snapshot, got %d", gRes.StatusCode)
	}
	if len(snap.MediaAssets) == 0 || snap.MediaAssets[0].ID != asset.ID {
		t.Fatalf("expected attached asset first in media_assets, got %+v", snap.MediaAssets)
	}
	if snap.Project.DurationMs != 1440000 {
		t.Fatalf("expected project duration updated to 1440000, got %d", snap.Project.DurationMs)
	}
}

func TestMediaUploadStreaming(t *testing.T) {
	srv, _, cleanup := newTestServer(t)
	defer cleanup()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	cRes, err := http.Post(ts.URL+"/api/projects", "application/json", strings.NewReader(`{"title_ru":"Upload Test"}`))
	if err != nil {
		t.Fatal(err)
	}
	var snap api.ProjectSnapshotDTO
	if err := json.NewDecoder(cRes.Body).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	_ = cRes.Body.Close()
	pid := snap.Project.ID

	// 1. Missing 'file' field returns 400.
	var emptyMP bytes.Buffer
	mwEmpty := multipart.NewWriter(&emptyMP)
	_ = mwEmpty.WriteField("other", "value")
	_ = mwEmpty.Close()
	badRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/media/upload", mwEmpty.FormDataContentType(), &emptyMP)
	if err != nil {
		t.Fatal(err)
	}
	_ = badRes.Body.Close()
	if badRes.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing file part, got %d", badRes.StatusCode)
	}

	// 2. Valid streaming multipart upload persists payload and streams back identically.
	payload := bytes.Repeat([]byte("MKVSTREAMDATA123"), 8192)
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("note", "ignored-leading-field")
	fw, _ := mw.CreateFormFile("file", "episode01.mkv")
	_, _ = fw.Write(payload)
	_ = mw.Close()

	upRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/media/upload", mw.FormDataContentType(), &mpBuf)
	if err != nil {
		t.Fatal(err)
	}
	var upOut struct {
		Asset api.MediaAssetDTO `json:"asset"`
	}
	if err := json.NewDecoder(upRes.Body).Decode(&upOut); err != nil {
		t.Fatal(err)
	}
	_ = upRes.Body.Close()
	if upRes.StatusCode != http.StatusOK || upOut.Asset.ID == "" {
		t.Fatalf("expected 200 media upload, got status=%d out=%+v", upRes.StatusCode, upOut)
	}

	streamRes, err := http.Get(ts.URL + "/api/projects/" + pid + "/media/assets/" + upOut.Asset.ID + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	gotBytes, _ := io.ReadAll(streamRes.Body)
	_ = streamRes.Body.Close()
	if streamRes.StatusCode != http.StatusOK || !bytes.Equal(gotBytes, payload) {
		t.Fatalf("streamed upload mismatch: status=%d len=%d (want %d)", streamRes.StatusCode, len(gotBytes), len(payload))
	}
}

func TestBatchCharactersReplaceAndAliasSpeakerBinding(t *testing.T) {
	srv, _, cleanup := newTestServer(t)
	defer cleanup()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Create project.
	cRes, err := http.Post(ts.URL+"/api/projects", "application/json", strings.NewReader(`{"title_ru":"Ковбой Бибоп","title_en":"Cowboy Bebop"}`))
	if err != nil {
		t.Fatal(err)
	}
	var snap api.ProjectSnapshotDTO
	if err := json.NewDecoder(cRes.Body).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	_ = cRes.Body.Close()
	pid := snap.Project.ID

	// 2. Add actor and initial character.
	actRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/actors", "application/json", strings.NewReader(`{"name":"Актёр 1","gender":"male"}`))
	if err != nil {
		t.Fatal(err)
	}
	var act api.ActorDTO
	_ = json.NewDecoder(actRes.Body).Decode(&act)
	_ = actRes.Body.Close()
	if act.ID == "" {
		t.Fatal("expected created actor ID")
	}

	oldCharRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/characters", "application/json", strings.NewReader(`{"name":"Old Char"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = oldCharRes.Body.Close()

	// 3. Batch create with replace=true must delete Old Char while keeping actors and inferring gender.
	batchBody := `{"replace":true,"characters":[{"name":"Спайк Шпигель","role":"Main","aliases":["Spike Spiegel"],"note":"Bounty hunter (he)"}]}`
	batchRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/characters/batch", "application/json", strings.NewReader(batchBody))
	if err != nil {
		t.Fatal(err)
	}
	var batchOut struct {
		Characters []api.CharacterDTO `json:"characters"`
	}
	if err := json.NewDecoder(batchRes.Body).Decode(&batchOut); err != nil {
		t.Fatal(err)
	}
	_ = batchRes.Body.Close()
	if batchRes.StatusCode != http.StatusOK || len(batchOut.Characters) != 1 {
		t.Fatalf("expected 1 replaced character, status=%d out=%+v", batchRes.StatusCode, batchOut)
	}
	spike := batchOut.Characters[0]
	if spike.Name != "Спайк Шпигель" || spike.Gender != "male" {
		t.Fatalf("expected Спайк Шпигель with inferred gender=male, got %+v", spike)
	}

	// Verify actors preserved & Old Char removed in snapshot.
	snapRes, err := http.Get(ts.URL + "/api/projects/" + pid)
	if err != nil {
		t.Fatal(err)
	}
	var updated api.ProjectSnapshotDTO
	_ = json.NewDecoder(snapRes.Body).Decode(&updated)
	_ = snapRes.Body.Close()
	if len(updated.Actors) != 1 || updated.Actors[0].ID != act.ID {
		t.Fatalf("expected actor %s to be preserved, got %+v", act.ID, updated.Actors)
	}
	if len(updated.Characters) != 1 || updated.Characters[0].ID != spike.ID {
		t.Fatalf("expected Old Char to be replaced by Spike, got %+v", updated.Characters)
	}

	// 4. Import SRT with both unambiguous first-name ("Spike:") and full alias ("Spike Spiegel:").
	srtPayload := "1\n00:00:01,000 --> 00:00:03,000\nSpike: Поехали!\n\n2\n00:00:04,000 --> 00:00:06,000\nSpike Spiegel: Я дома.\n"
	subRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/subtitles/import", "text/plain; charset=utf-8", strings.NewReader(srtPayload))
	if err != nil {
		t.Fatal(err)
	}
	var subOut struct {
		Count    int                    `json:"count"`
		Snapshot api.ProjectSnapshotDTO `json:"snapshot"`
	}
	if err := json.NewDecoder(subRes.Body).Decode(&subOut); err != nil {
		t.Fatal(err)
	}
	_ = subRes.Body.Close()
	if subRes.StatusCode != http.StatusOK || subOut.Count != 2 || len(subOut.Snapshot.Cues) != 2 {
		t.Fatalf("expected 2 imported cues, status=%d out=%+v", subRes.StatusCode, subOut)
	}
	for i, cue := range subOut.Snapshot.Cues {
		if cue.CharacterID != spike.ID {
			t.Fatalf("cue[%d] character_id = %q, want %q (Spike Spiegel)", i, cue.CharacterID, spike.ID)
		}
	}
}

func TestBatchCharactersDedupeAndAvatarPriority(t *testing.T) {
	srv, _, cleanup := newTestServer(t)
	defer cleanup()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	cRes, err := http.Post(ts.URL+"/api/projects", "application/json", strings.NewReader(`{"title_ru":"Фрирен","title_en":"Frieren"}`))
	if err != nil {
		t.Fatal(err)
	}
	var snap api.ProjectSnapshotDTO
	if err := json.NewDecoder(cRes.Body).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	_ = cRes.Body.Close()

	body := `{"replace":true,"characters":[
		{"name":"Фрирен","role":"Supporting","aliases":["Frieren"]},
		{"name":"Фрирен","role":"Main","aliases":["Frieren"],"avatar_url":"https://img/frieren.jpg"},
		{"name":"Химмель","role":"Supporting","aliases":["Himmel"]}
	]}`
	res, err := http.Post(ts.URL+"/api/projects/"+snap.Project.ID+"/characters/batch", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var out struct {
		Characters []api.CharacterDTO `json:"characters"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK || len(out.Characters) != 2 {
		t.Fatalf("expected 2 deduped characters, status=%d out=%+v", res.StatusCode, out)
	}
	first := out.Characters[0]
	if first.Name != "Фрирен" || first.AvatarURL == "" || first.Role != "Main" {
		t.Fatalf("expected illustrated Main Фрирен first, got %+v", first)
	}
	if out.Characters[1].Name != "Химмель" {
		t.Fatalf("unexpected second character: %+v", out.Characters[1])
	}
}

func TestBatchCharDedupAndDubberClusterResolution(t *testing.T) {
	srv, _, cleanup := newTestServer(t)
	defer cleanup()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	cRes, err := http.Post(ts.URL+"/api/projects", "application/json", strings.NewReader(`{"title_ru":"Ночь дурака","title_en":"Fool Night"}`))
	if err != nil {
		t.Fatal(err)
	}
	var projSnap api.ProjectSnapshotDTO
	if err := json.NewDecoder(cRes.Body).Decode(&projSnap); err != nil {
		t.Fatal(err)
	}
	_ = cRes.Body.Close()
	pid := projSnap.Project.ID

	// 1. Batch character dedup: Toshirou Kamiya + Тосиро Камия merge, while
	// Минэ Яцука vs Акира Яцука and Персонаж З vs Персонаж С stay separate.
	batchPayload := `{
		"replace": true,
		"characters": [
			{"name": "Toshirou Kamiya", "role": "Main", "gender": "male", "aliases": ["Тосиро Камия"]},
			{"name": "Тосиро Камия", "role": "Main", "gender": "male", "aliases": ["Toushirou Kamiya"]},
			{"name": "Ё Кунибэ", "role": "Main", "gender": "male", "aliases": ["Yoh Kunibe"]},
			{"name": "Минэ Яцука", "role": "Supporting", "gender": "female"},
			{"name": "Акира Яцука", "role": "Supporting", "gender": "male"},
			{"name": "Ёмико", "role": "Supporting", "gender": "female"},
			{"name": "Персонаж З", "role": "Supporting", "gender": "neutral"},
			{"name": "Персонаж С", "role": "Supporting", "gender": "neutral"}
		]
	}`
	bRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/characters/batch", "application/json", strings.NewReader(batchPayload))
	if err != nil {
		t.Fatal(err)
	}
	var batchOut struct {
		Characters []api.CharacterDTO `json:"characters"`
	}
	if err := json.NewDecoder(bRes.Body).Decode(&batchOut); err != nil {
		t.Fatal(err)
	}
	_ = bRes.Body.Close()
	if bRes.StatusCode != http.StatusOK || len(batchOut.Characters) != 7 {
		t.Fatalf("expected 7 deduplicated characters (Toshirou/Тосиро merged, family/single-letter separate), got %d (status=%d): %+v", len(batchOut.Characters), bRes.StatusCode, batchOut.Characters)
	}

	// 2. Dubber-nickname ASS with self-intros, vocatives, generic roles, and non-speech signs.
	dubberASS := strings.Join([]string{
		"[Script Info]",
		"ScriptType: v4.00+",
		"[Events]",
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
		"Dialogue: 0,0:00:01.00,0:00:03.00,Oform,,0,0,0,,Фоновая надпись",
		"Dialogue: 0,0:00:04.00,0:00:06.00,Default,Стакан,0,0,0,,Меня зовут Ё Куни́бэ",
		"Dialogue: 0,0:00:07.00,0:00:09.00,Default,Рени,0,0,0,,Меня зовут Минэ́ Я́цка",
		"Dialogue: 0,0:00:10.00,0:00:12.00,Default,Эйб,0,0,0,,Не умирай, Ёмико!",
		"Dialogue: 0,0:00:13.00,0:00:15.00,Default,Гусь,0,0,0,,Держись, я помогу тебе!",
		"Dialogue: 0,0:00:16.00,0:00:18.00,Default,Эйб,0,0,0,,Я пошёл проверять архив",
		"Dialogue: 0,0:00:19.00,0:00:21.00,Default,Эйб,0,0,0,,Всё в порядке, я успел",
		"Dialogue: 0,0:00:22.00,0:00:24.00,Default,растение м,0,0,0,,Шшш...",
		"Dialogue: 0,0:00:25.00,0:00:27.00,Default,охранник1,0,0,0,,Стой! Предъявите пропуск!",
	}, "\n")

	iRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/subtitles/import?encoding=utf-8", "text/plain", strings.NewReader(dubberASS))
	if err != nil {
		t.Fatal(err)
	}
	var impOut struct {
		Count    int                    `json:"count"`
		Snapshot api.ProjectSnapshotDTO `json:"snapshot"`
	}
	if err := json.NewDecoder(iRes.Body).Decode(&impOut); err != nil {
		t.Fatal(err)
	}
	_ = iRes.Body.Close()
	if iRes.StatusCode != http.StatusOK || impOut.Count != 8 {
		t.Fatalf("expected 8 speech cues (Oform dropped), got count=%d status=%d", impOut.Count, iRes.StatusCode)
	}

	charByID := make(map[string]api.CharacterDTO, len(impOut.Snapshot.Characters))
	for _, ch := range impOut.Snapshot.Characters {
		charByID[ch.ID] = ch
		switch strings.ToLower(ch.Name) {
		case "стакан", "рени", "эйб", "гусь":
			t.Fatalf("dubber nickname leaked into character cast: %+v", ch)
		}
	}

	if len(impOut.Snapshot.Cues) != 8 {
		t.Fatalf("expected 8 cues, got %d", len(impOut.Snapshot.Cues))
	}
	if got := charByID[impOut.Snapshot.Cues[0].CharacterID].Name; got != "Ё Кунибэ" {
		t.Fatalf("expected Стакан self-intro mapped to Ё Кунибэ, got %q", got)
	}
	if got := charByID[impOut.Snapshot.Cues[1].CharacterID].Name; got != "Минэ Яцука" {
		t.Fatalf("expected Рени self-intro mapped to Минэ Яцука, got %q", got)
	}
	if got := charByID[impOut.Snapshot.Cues[3].CharacterID].Name; got != "Ёмико" {
		t.Fatalf("expected Гусь responding to vocative 'Не умирай, Ёмико!' mapped to Ёмико, got %q", got)
	}
	if got := charByID[impOut.Snapshot.Cues[6].CharacterID]; got.Name != "Растение (М)" || got.Gender != "male" {
		t.Fatalf("expected cleaned generic character 'Растение (М)' (male), got %+v", got)
	}
	if got := charByID[impOut.Snapshot.Cues[7].CharacterID].Name; got != "Охранник 1" {
		t.Fatalf("expected cleaned generic character 'Охранник 1', got %q", got)
	}
}

func TestUnnamedCuesEpisodePoolCompoundAndTypoSpeakers(t *testing.T) {
	srv, _, cleanup := newTestServer(t)
	defer cleanup()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	cRes, err := http.Post(ts.URL+"/api/projects", "application/json", strings.NewReader(`{"title_ru":"Блич"}`))
	if err != nil {
		t.Fatal(err)
	}
	var projSnap api.ProjectSnapshotDTO
	if err := json.NewDecoder(cRes.Body).Decode(&projSnap); err != nil {
		t.Fatal(err)
	}
	_ = cRes.Body.Close()
	pid := projSnap.Project.ID

	batchPayload := `{
		"replace": true,
		"characters": [
			{"name": "Ичиго Куросаки", "role": "Main", "gender": "male"},
			{"name": "Рукия Кучики", "role": "Main", "gender": "female"},
			{"name": "Хирагиси", "role": "Supporting", "gender": "male"},
			{"name": "Неупомянутый массовка", "role": "Supporting", "gender": "neutral"}
		]
	}`
	bRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/characters/batch", "application/json", strings.NewReader(batchPayload))
	if err != nil {
		t.Fatal(err)
	}
	_ = bRes.Body.Close()

	ass := strings.Join([]string{
		"[Script Info]",
		"ScriptType: v4.00+",
		"[Events]",
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
		"Dialogue: 0,0:00:01.00,0:00:03.00,Default,,0,0,0,,Меня зовут Ичиго Куросаки.",
		"Dialogue: 0,0:00:05.00,0:00:07.00,Default,,0,0,0,,Я пришла забрать твою силу, Ичиго!",
		"Dialogue: 0,0:00:09.00,0:00:11.00,Default,Храгиши,0,0,0,,Проверь датчик!",
		"Dialogue: 0,0:00:12.00,0:00:14.00,Default,Ичиго Куросаки; Рукия Кучики,0,0,0,,Берегись!",
	}, "\n")

	iRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/subtitles/import?encoding=utf-8", "text/plain", strings.NewReader(ass))
	if err != nil {
		t.Fatal(err)
	}
	var impOut struct {
		Count    int                    `json:"count"`
		Snapshot api.ProjectSnapshotDTO `json:"snapshot"`
	}
	if err := json.NewDecoder(iRes.Body).Decode(&impOut); err != nil {
		t.Fatal(err)
	}
	_ = iRes.Body.Close()
	if iRes.StatusCode != http.StatusOK || len(impOut.Snapshot.Cues) != 4 {
		t.Fatalf("unexpected import response status=%d count=%d", iRes.StatusCode, len(impOut.Snapshot.Cues))
	}
	if len(impOut.Snapshot.Characters) != 4 {
		t.Fatalf("expected 1-edit typo 'Храгиси' and compound 'Ичиго Куросаки; Рукия Кучики' to reuse existing 4 characters, got %d: %+v", len(impOut.Snapshot.Characters), impOut.Snapshot.Characters)
	}

	charByID := make(map[string]string, len(impOut.Snapshot.Characters))
	for _, ch := range impOut.Snapshot.Characters {
		charByID[ch.ID] = ch.Name
	}
	if charByID[impOut.Snapshot.Cues[0].CharacterID] != "Ичиго Куросаки" {
		t.Fatalf("expected cue 0 self-intro -> Ичиго Куросаки, got %q", charByID[impOut.Snapshot.Cues[0].CharacterID])
	}
	if charByID[impOut.Snapshot.Cues[1].CharacterID] != "Рукия Кучики" {
		t.Fatalf("expected cue 1 female verb ('пришла') -> Рукия Кучики, got %q", charByID[impOut.Snapshot.Cues[1].CharacterID])
	}
	if charByID[impOut.Snapshot.Cues[2].CharacterID] != "Хирагиси" {
		t.Fatalf("expected 1-edit typo 'Храгиши' -> Хирагиси, got %q", charByID[impOut.Snapshot.Cues[2].CharacterID])
	}
	if charByID[impOut.Snapshot.Cues[3].CharacterID] != "Ичиго Куросаки" {
		t.Fatalf("expected compound speaker -> Ичиго Куросаки, got %q", charByID[impOut.Snapshot.Cues[3].CharacterID])
	}
	if impOut.Snapshot.SubtitleSourceMetrics != nil {
		t.Fatalf("expected nil subtitle_source_metrics when ASS has no [V4+ Styles], got %+v", impOut.Snapshot.SubtitleSourceMetrics)
	}

	assWithStyle := strings.Join([]string{
		"[Script Info]",
		"ScriptType: v4.00+",
		"PlayResX: 1920",
		"PlayResY: 1080",
		"[V4+ Styles]",
		"Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding",
		"Style: Основной,Tahoma,66,&H00FFFFFF,&H000000FF,&H00000000,&H96000000,0,0,0,0,100,100,0,0,1,2,2,2,30,30,60,204",
		"[Events]",
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
		"Dialogue: 0,0:00:01.00,0:00:03.00,Основной,Ичиго Куросаки,0,0,0,,Привет.",
	}, "\n")
	iRes2, err := http.Post(ts.URL+"/api/projects/"+pid+"/subtitles/import?encoding=utf-8", "text/plain", strings.NewReader(assWithStyle))
	if err != nil {
		t.Fatal(err)
	}
	var impOut2 struct {
		Snapshot api.ProjectSnapshotDTO `json:"snapshot"`
	}
	if err := json.NewDecoder(iRes2.Body).Decode(&impOut2); err != nil {
		t.Fatal(err)
	}
	_ = iRes2.Body.Close()
	if impOut2.Snapshot.SubtitleSourceMetrics == nil || impOut2.Snapshot.SubtitleSourceMetrics.DubDeskSize != 37 || impOut2.Snapshot.SubtitleSourceMetrics.BottomOffset != 5.5 {
		t.Fatalf("expected subtitle_source_metrics {DubDeskSize:37, BottomOffset:5.5}, got %+v", impOut2.Snapshot.SubtitleSourceMetrics)
	}
}

func TestCharacterVoiceSampleEndpoint(t *testing.T) {
	srv, _, cleanup := newTestServer(t)
	defer cleanup()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Create project with Spike character and two clean dialogue cues.
	crRes, err := http.Post(ts.URL+"/api/projects", "application/json", strings.NewReader(`{"title_ru":"Voice Sample Test","title_en":"Voice Sample Test"}`))
	if err != nil {
		t.Fatal(err)
	}
	var snap api.ProjectSnapshotDTO
	if err := json.NewDecoder(crRes.Body).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	_ = crRes.Body.Close()
	pid := snap.Project.ID

	chRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/characters", "application/json", strings.NewReader(`{"name":"Spike","role":"Main","gender":"male"}`))
	if err != nil {
		t.Fatal(err)
	}
	var spike api.CharacterDTO
	if err := json.NewDecoder(chRes.Body).Decode(&spike); err != nil {
		t.Fatal(err)
	}
	_ = chRes.Body.Close()

	for _, body := range []string{
		`{"character_id":"` + spike.ID + `","start_ms":500,"end_ms":3000,"text":"Первая тестовая реплика для проверки голоса."}`,
		`{"character_id":"` + spike.ID + `","start_ms":3600,"end_ms":5600,"text":"Вторая тестовая реплика из конца ролика."}`,
	} {
		qRes, qerr := http.Post(ts.URL+"/api/projects/"+pid+"/cues", "application/json", strings.NewReader(body))
		if qerr != nil {
			t.Fatal(qerr)
		}
		_ = qRes.Body.Close()
		if qRes.StatusCode != http.StatusOK {
			t.Fatalf("failed to create cue: status=%d", qRes.StatusCode)
		}
	}

	ffmpegPath, ffprobePath := media.NewDetector("", "").ResolvePaths()
	if ffmpegPath == "" || ffprobePath == "" {
		if os.Getenv("DUBDESK_REQUIRE_FFMPEG") == "1" {
			t.Fatalf("DUBDESK_REQUIRE_FFMPEG=1 but ffmpeg/ffprobe not found")
		}
		noFFmpegRes, err := http.Get(ts.URL + "/api/projects/" + pid + "/characters/" + spike.ID + "/voice-sample?index=0")
		if err != nil {
			t.Fatal(err)
		}
		_ = noFFmpegRes.Body.Close()
		if noFFmpegRes.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 when ffmpeg unavailable, got %d", noFFmpegRes.StatusCode)
		}
		t.Skip("ffmpeg/ffprobe unavailable; skipping voice sample extraction test")
	}

	// Configure test server detector to use resolved FFmpeg/ffprobe.
	cfgBody, _ := json.Marshal(map[string]any{"ffmpeg_path": ffmpegPath, "ffprobe_path": ffprobePath})
	cfgRes, err := http.Post(ts.URL+"/api/system/ffmpeg/configure", "application/json", bytes.NewReader(cfgBody))
	if err != nil {
		t.Fatal(err)
	}
	_ = cfgRes.Body.Close()

	// 1. Without any video attached, endpoint returns 404.
	noVidRes, err := http.Get(ts.URL + "/api/projects/" + pid + "/characters/" + spike.ID + "/voice-sample?index=0")
	if err != nil {
		t.Fatal(err)
	}
	_ = noVidRes.Body.Close()
	if noVidRes.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 when no video attached, got %d", noVidRes.StatusCode)
	}

	// 2. Generate 6s synthetic MP4 and upload via /media/upload.
	mp4Path := filepath.Join(t.TempDir(), "voice_src.mp4")
	ctx := context.Background()
	genCmd := exec.CommandContext(ctx, ffmpegPath,
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=duration=6:size=160x90:rate=24",
		"-f", "lavfi", "-i", "sine=frequency=330:duration=6",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "ultrafast",
		"-c:a", "aac", "-shortest", mp4Path,
	)
	if out, err := genCmd.CombinedOutput(); err != nil {
		fallback := exec.CommandContext(ctx, ffmpegPath,
			"-y", "-hide_banner", "-loglevel", "error",
			"-f", "lavfi", "-i", "testsrc2=duration=6:size=160x90:rate=24",
			"-f", "lavfi", "-i", "sine=frequency=330:duration=6",
			"-c:v", "mpeg4", "-c:a", "aac", "-shortest", mp4Path,
		)
		if out2, err2 := fallback.CombinedOutput(); err2 != nil {
			t.Fatalf("failed generating synthetic mp4: %v (%s) / %v (%s)", err, string(out), err2, string(out2))
		}
	}
	mp4Bytes, err := os.ReadFile(mp4Path)
	if err != nil {
		t.Fatal(err)
	}
	var mbuf bytes.Buffer
	mw := multipart.NewWriter(&mbuf)
	fw, err := mw.CreateFormFile("file", "voice_src.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(mp4Bytes); err != nil {
		t.Fatal(err)
	}
	_ = mw.Close()
	upReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/projects/"+pid+"/media/upload", &mbuf)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRes, err := http.DefaultClient.Do(upReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = upRes.Body.Close()
	if upRes.StatusCode != http.StatusOK {
		t.Fatalf("media upload failed: status=%d", upRes.StatusCode)
	}

	// 3. First fetch is a cache miss and returns audio/mp4 with metadata headers.
	s0URL := ts.URL + "/api/projects/" + pid + "/characters/" + spike.ID + "/voice-sample?index=0"
	r1, err := http.Get(s0URL)
	if err != nil {
		t.Fatal(err)
	}
	b1, _ := io.ReadAll(r1.Body)
	_ = r1.Body.Close()
	if r1.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on voice sample miss, got %d: %s", r1.StatusCode, string(b1))
	}
	if ct := r1.Header.Get("Content-Type"); !strings.HasPrefix(ct, "audio/mp4") {
		t.Fatalf("expected Content-Type audio/mp4, got %q", ct)
	}
	if r1.Header.Get("X-Voice-Sample-Cache") != "miss" {
		t.Fatalf("expected cache miss on first request, got %q", r1.Header.Get("X-Voice-Sample-Cache"))
	}
	if r1.Header.Get("X-Voice-Sample-Total") != "2" {
		t.Fatalf("expected total=2 candidates, got %q", r1.Header.Get("X-Voice-Sample-Total"))
	}
	if len(b1) < 256 {
		t.Fatalf("expected non-empty m4a payload, got %d bytes", len(b1))
	}
	cue0ID := r1.Header.Get("X-Voice-Sample-Cue-Id")
	start0 := r1.Header.Get("X-Voice-Sample-Start-Ms")

	// 4. Repeat request hits disk cache.
	r2, err := http.Get(s0URL)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(r2.Body)
	_ = r2.Body.Close()
	if r2.StatusCode != http.StatusOK || r2.Header.Get("X-Voice-Sample-Cache") != "hit" {
		t.Fatalf("expected cache hit on repeat, status=%d cache=%q", r2.StatusCode, r2.Header.Get("X-Voice-Sample-Cache"))
	}

	// 5. Index 1 returns a different cue.
	r3, err := http.Get(ts.URL + "/api/projects/" + pid + "/characters/" + spike.ID + "/voice-sample?index=1")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(r3.Body)
	_ = r3.Body.Close()
	if r3.StatusCode != http.StatusOK || r3.Header.Get("X-Voice-Sample-Cue-Id") == cue0ID {
		t.Fatalf("expected distinct cue for index=1, status=%d cue=%q (same as %q)", r3.StatusCode, r3.Header.Get("X-Voice-Sample-Cue-Id"), cue0ID)
	}

	// 6. Shifting cues invalidates cache and shifts start timestamp header.
	shRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/cues/shift", "application/json", strings.NewReader(`{"delta_ms":250}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = shRes.Body.Close()
	if shRes.StatusCode != http.StatusOK {
		t.Fatalf("cue shift failed: status=%d", shRes.StatusCode)
	}

	r4, err := http.Get(s0URL)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(r4.Body)
	_ = r4.Body.Close()
	if r4.StatusCode != http.StatusOK || r4.Header.Get("X-Voice-Sample-Cache") != "miss" {
		t.Fatalf("expected cache miss after cue shift, status=%d cache=%q", r4.StatusCode, r4.Header.Get("X-Voice-Sample-Cache"))
	}
	if r4.Header.Get("X-Voice-Sample-Start-Ms") == start0 {
		t.Fatalf("expected shifted start ms header, still %q", start0)
	}
}

func TestUnattributedSRTImportAndVoiceSampleGuard(t *testing.T) {
	srv, _, cleanup := newTestServer(t)
	defer cleanup()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	crRes, err := http.Post(ts.URL+"/api/projects", "application/json", strings.NewReader(`{"title_ru":"Unattributed SRT","title_en":"Unattributed SRT"}`))
	if err != nil {
		t.Fatal(err)
	}
	var snap api.ProjectSnapshotDTO
	if err := json.NewDecoder(crRes.Body).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	_ = crRes.Body.Close()
	pid := snap.Project.ID

	// Seed 5 real characters.
	batchBody := `{"characters":[
		{"name":"Фрирен","role":"Main","gender":"female"},
		{"name":"Ферн","role":"Main","gender":"female"},
		{"name":"Штарк","role":"Main","gender":"male"},
		{"name":"Химмель","role":"Supporting","gender":"male"},
		{"name":"Хайтер","role":"Supporting","gender":"male"}
	]}`
	bRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/characters/batch", "application/json", strings.NewReader(batchBody))
	if err != nil {
		t.Fatal(err)
	}
	_ = bRes.Body.Close()

	// Build a 12-cue plain SRT with chapter/preview colons that must NOT become characters.
	var sb strings.Builder
	lines := []string{
		"Глава 5: «Фантом»",
		"Дорога предстоит долгая.",
		"Пойдём той же дорогой.",
		"На северном краю материка.",
		"Он встал перед драконом.",
		"Даже пальцем пошевелить не мог.",
		"Научил всему, что умею.",
		"Отношения не про время.",
		"Снова помянешь сотую часть жизни?",
		"Развеять их просто:",
		"Пора двигаться дальше.",
		"ДАЛЕЕ: Глава 6",
	}
	for i, line := range lines {
		sec := 1 + i*3
		sb.WriteString(strings.Join([]string{
			string(rune('1' + (i / 10))),
			"00:00:" + string(rune('0'+sec/10)) + string(rune('0'+sec%10)) + ",000 --> 00:00:" + string(rune('0'+(sec+2)/10)) + string(rune('0'+(sec+2)%10)) + ",000",
			line,
			"",
			"",
		}, "\n"))
	}

	iRes, err := http.Post(ts.URL+"/api/projects/"+pid+"/subtitles/import?encoding=utf-8", "text/plain; charset=utf-8", strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	var impOut struct {
		Count    int                    `json:"count"`
		Snapshot api.ProjectSnapshotDTO `json:"snapshot"`
	}
	if err := json.NewDecoder(iRes.Body).Decode(&impOut); err != nil {
		t.Fatal(err)
	}
	_ = iRes.Body.Close()
	if iRes.StatusCode != http.StatusOK || len(impOut.Snapshot.Cues) != 12 {
		t.Fatalf("unexpected import status=%d cues=%d", iRes.StatusCode, len(impOut.Snapshot.Cues))
	}
	if len(impOut.Snapshot.Characters) != 5 {
		t.Fatalf("expected no fake characters created from SRT colons, got %d: %+v", len(impOut.Snapshot.Characters), impOut.Snapshot.Characters)
	}
	for _, c := range impOut.Snapshot.Cues {
		if c.CharacterID != "" {
			t.Fatalf("expected unattributed SRT cue left unassigned, got %+v", c)
		}
	}
	if !impOut.Snapshot.SubtitlesUnattributed || impOut.Snapshot.SubtitlesLegacyGuessed {
		t.Fatalf("expected unattributed=true legacy=false, got unattributed=%v legacy=%v", impOut.Snapshot.SubtitlesUnattributed, impOut.Snapshot.SubtitlesLegacyGuessed)
	}

	// Simulate legacy round-robin DB state by spreading all 12 cues across all 5 characters.
	for i, c := range impOut.Snapshot.Cues {
		chID := impOut.Snapshot.Characters[i%len(impOut.Snapshot.Characters)].ID
		req, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/cues/"+c.ID, strings.NewReader(`{"character_id":"`+chID+`"}`))
		req.Header.Set("Content-Type", "application/json")
		pRes, perr := http.DefaultClient.Do(req)
		if perr != nil {
			t.Fatal(perr)
		}
		_ = pRes.Body.Close()
	}

	// Ensure snapshot flags legacy round-robin.
	gRes, err := http.Get(ts.URL + "/api/projects/" + pid)
	if err != nil {
		t.Fatal(err)
	}
	var legacySnap api.ProjectSnapshotDTO
	if err := json.NewDecoder(gRes.Body).Decode(&legacySnap); err != nil {
		t.Fatal(err)
	}
	_ = gRes.Body.Close()
	if !legacySnap.SubtitlesUnattributed || !legacySnap.SubtitlesLegacyGuessed {
		t.Fatalf("expected unattributed=true legacy=true, got unattributed=%v legacy=%v", legacySnap.SubtitlesUnattributed, legacySnap.SubtitlesLegacyGuessed)
	}

	// Ensure voice-sample endpoint refuses legacy round-robin cues with 422 when FFmpeg is configured.
	ffmpegPath, ffprobePath := media.NewDetector("", "").ResolvePaths()
	if ffmpegPath == "" || ffprobePath == "" {
		if os.Getenv("DUBDESK_REQUIRE_FFMPEG") == "1" {
			t.Fatal("DUBDESK_REQUIRE_FFMPEG=1 but ffmpeg/ffprobe not found")
		}
		t.Skip("ffmpeg/ffprobe unavailable; skipping 422 voice sample guard assertion")
	}
	cfgBody, _ := json.Marshal(map[string]any{"ffmpeg_path": ffmpegPath, "ffprobe_path": ffprobePath})
	cfgRes, err := http.Post(ts.URL+"/api/system/ffmpeg/configure", "application/json", bytes.NewReader(cfgBody))
	if err != nil {
		t.Fatal(err)
	}
	_ = cfgRes.Body.Close()

	vsRes, err := http.Get(ts.URL + "/api/projects/" + pid + "/characters/" + legacySnap.Characters[0].ID + "/voice-sample?index=0")
	if err != nil {
		t.Fatal(err)
	}
	_ = vsRes.Body.Close()
	if vsRes.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on legacy round-robin voice sample, got %d", vsRes.StatusCode)
	}
}

func TestCatalogRecommendationsEndpoint(t *testing.T) {
	srv, _, cleanup := newTestServer(t)
	defer cleanup()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	res, err := http.Get(ts.URL + "/api/catalog/recommendations?seasons=3&limit=12")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK from recommendations endpoint, got %d", res.StatusCode)
	}
	var payload catalog.RecommendationsResponse
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		t.Fatalf("decode recommendations response: %v", err)
	}
	if len(payload.Seasons) != 3 || payload.Items == nil || !payload.Status.OK {
		t.Fatalf("unexpected recommendations payload: %+v", payload)
	}
}
