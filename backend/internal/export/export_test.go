package export

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRGBHexToReaperColor(t *testing.T) {
	// #3B82F6 -> R=3B, G=82, B=F6 -> 0x01F6823B
	got := RGBHexToReaperColor("#3B82F6")
	want := 0x01F6823B
	if got != want {
		t.Fatalf("RGBHexToReaperColor(#3B82F6) = 0x%08X, want 0x%08X", got, want)
	}
	if got := RGBHexToReaperColor("#FF0000"); got != 0x010000FF {
		t.Fatalf("red = 0x%08X, want 0x010000FF", got)
	}
}

func TestGenerateRPPAndRejectAbsolutePaths(t *testing.T) {
	proj := ProjectExport{
		Title:        "Ковбой Бибоп",
		FPSNum:       24000,
		FPSDen:       1001,
		DurationMs:   60000,
		SampleRate:   48000,
		VideoRelPath: "media/ep01.mkv",
		MERelPath:    "media/me_instrumental.flac",
		Cues: []CueExport{
			{ID: "c1", StartMs: 2000, EndMs: 5500, Character: "Spike", Actor: "Алексей", Text: "Как вода, приятель!", ColorHex: "#3B82F6"},
		},
		Tracks: []TrackExport{
			{
				Name:     "Алексей — Spike",
				ColorHex: "#3B82F6",
				Volume:   1.0,
				Items: []ItemExport{
					{Name: "Take 1", RelPath: "stems/session_1/actor1_t1.wav", PositionMs: 2000, LengthMs: 3500, Volume: 1.0},
				},
			},
		},
	}

	rpp, err := GenerateRPP(proj)
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(rpp, "\uFEFF") {
		t.Fatal("RPP must be UTF-8 without BOM")
	}
	if !strings.Contains(rpp, "PROJRATE 23.976023976 0 0") {
		t.Fatalf("expected exact 23.976023976 FPS in RPP:\n%s", rpp)
	}
	if !strings.Contains(rpp, "<NOTES") || !strings.Contains(rpp, "|Как вода, приятель!") {
		t.Fatalf("expected HeDa <NOTES> block in RPP:\n%s", rpp)
	}
	if !strings.Contains(rpp, `FILE "stems/session_1/actor1_t1.wav"`) {
		t.Fatalf("expected relative stem path in RPP:\n%s", rpp)
	}

	// Reject absolute paths
	bad := proj
	bad.VideoRelPath = "/home/user/ep01.mkv"
	if _, err := GenerateRPP(bad); err == nil {
		t.Fatal("expected error for absolute VideoRelPath")
	}
}

func TestGenerateOTIOAndStemsZip(t *testing.T) {
	tmp := t.TempDir()
	stemPath := filepath.Join(tmp, "stems", "session_1", "a1.wav")
	if err := os.MkdirAll(filepath.Dir(stemPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stemPath, []byte("RIFFmockwav"), 0o644); err != nil {
		t.Fatal(err)
	}

	proj := ProjectExport{
		Title:        "Cowboy Bebop",
		FPSNum:       24000,
		FPSDen:       1001,
		DurationMs:   30000,
		VideoRelPath: "media/ep01.mkv",
		Cues: []CueExport{
			{ID: "c1", StartMs: 1000, EndMs: 4000, Character: "Spike", Text: "Bang."},
		},
		Tracks: []TrackExport{
			{
				Name:   "Actor 1",
				Volume: 1.0,
				Items: []ItemExport{
					{Name: "t1", RelPath: "stems/session_1/a1.wav", PositionMs: 1000, LengthMs: 3000, Volume: 1.0},
				},
			},
		},
	}

	otioRaw, err := GenerateOTIO(proj)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(otioRaw, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["OTIO_SCHEMA"] != "Timeline.1" {
		t.Fatalf("unexpected OTIO schema: %v", parsed["OTIO_SCHEMA"])
	}

	var zipBuf bytes.Buffer
	err = WriteStemsZip(&zipBuf, tmp, "cowboy", proj, map[string][]byte{
		"subtitles/working.ass": []byte("[Script Info]\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBuf.Bytes()), int64(zipBuf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	names := make(map[string]bool)
	for _, f := range zr.File {
		names[f.Name] = true
	}
	for _, want := range []string{"exports/cowboy.rpp", "exports/cowboy.otio", "subtitles/working.ass", "stems/session_1/a1.wav"} {
		if !names[want] {
			t.Fatalf("missing %s in stems zip (got %v)", want, names)
		}
	}
}
