package subtitles

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

func TestParseASSCommasAndFormatting(t *testing.T) {
	ass := `[Script Info]
Title: Test

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:01:02.10,0:01:05.00,Default,Spike,0,0,0,,{\pos(320,240)}Привет, мир, как дела?\NХорошо!
Dialogue: 0,0:01:06.00,0:01:09.00,Default,Default,0,0,0,,OpenSubtitles.org - free subtitles
`
	res, err := Parse([]byte(ass), "auto")
	if err != nil {
		t.Fatal(err)
	}
	if res.Format != "ass" {
		t.Fatalf("expected format ass, got %s", res.Format)
	}
	if len(res.Cues) != 1 {
		t.Fatalf("expected 1 filtered cue, got %d", len(res.Cues))
	}
	c := res.Cues[0]
	if c.Speaker != "Spike" {
		t.Fatalf("expected speaker Spike, got %q", c.Speaker)
	}
	if c.StartMs != 62100 || c.EndMs != 65000 {
		t.Fatalf("unexpected timestamps: %d -> %d", c.StartMs, c.EndMs)
	}
	wantText := "Привет, мир, как дела?\nХорошо!"
	if c.Text != wantText {
		t.Fatalf("text = %q, want %q", c.Text, wantText)
	}
}

func TestParseWindows1251AndUTF16LE(t *testing.T) {
	srtUTF8 := "1\n00:00:01,000 --> 00:00:03,500\nSpike: Привет, Джет!\n"

	win1251Bytes, _, err := transform.Bytes(charmap.Windows1251.NewEncoder(), []byte(srtUTF8))
	if err != nil {
		t.Fatal(err)
	}
	resWin, err := Parse(win1251Bytes, "auto")
	if err != nil {
		t.Fatal(err)
	}
	if resWin.Encoding != "windows-1251" || len(resWin.Cues) != 1 {
		t.Fatalf("unexpected win1251 result: %+v", resWin)
	}
	if resWin.Cues[0].Speaker != "Spike" || resWin.Cues[0].Text != "Привет, Джет!" {
		t.Fatalf("unexpected win1251 cue: %+v", resWin.Cues[0])
	}

	utf16Bytes, _, err := transform.Bytes(unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder(), []byte(srtUTF8))
	if err != nil {
		t.Fatal(err)
	}
	res16, err := Parse(utf16Bytes, "auto")
	if err != nil {
		t.Fatal(err)
	}
	if res16.Encoding != "utf-16le" || len(res16.Cues) != 1 || res16.Cues[0].Text != "Привет, Джет!" {
		t.Fatalf("unexpected utf16le result: %+v", res16)
	}
}

func TestParseNo450CueCap(t *testing.T) {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for i := range 2500 {
		start := i * 2000
		end := start + 1500
		fmt.Fprintf(&b, "%s --> %s\nРеплика номер %d\n\n", formatVttTimeMs(int64(start)), formatVttTimeMs(int64(end)), i+1)
	}
	res, err := Parse([]byte(b.String()), "auto")
	if err != nil {
		t.Fatal(err)
	}
	if res.Format != "vtt" || len(res.Cues) != 2500 {
		t.Fatalf("expected 2500 vtt cues without cap, got format=%s count=%d", res.Format, len(res.Cues))
	}
}

func TestExportRoundtrips(t *testing.T) {
	cues := []Cue{
		{StartMs: 1000, EndMs: 4250, Speaker: "Spike", ActorName: "Алексей В.", Status: "recorded", Text: "Как вода, приятель!", SecondaryText: "Be like water, pal!"},
	}
	presets := BuiltinPresets()
	ass := ExportASS("Cowboy Bebop", cues, presets[0].Style)
	if !strings.Contains(ass, "Dialogue: 0,0:00:01.00,0:00:04.25,Default,Spike,0,0,0,,Как вода, приятель!") {
		t.Fatalf("unexpected ASS output:\n%s", ass)
	}

	srt := ExportSRT(cues, true)
	if !strings.Contains(srt, "00:00:01,000 --> 00:00:04,250\nSpike: Как вода, приятель!") {
		t.Fatalf("unexpected SRT output:\n%s", srt)
	}

	csvBytes, err := ExportCSV(cues)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(csvBytes, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("expected UTF-8 BOM in CSV export")
	}
	parsedCSV, err := Parse(csvBytes, "auto")
	if err != nil {
		t.Fatal(err)
	}
	if len(parsedCSV.Cues) != 1 || parsedCSV.Cues[0].Text != "Как вода, приятель!" {
		t.Fatalf("CSV roundtrip failed: %+v", parsedCSV)
	}
}

func FuzzParseSubtitles(f *testing.F) {
	f.Add([]byte("[Script Info]\nTitle: Test\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:01.00,0:00:03.50,Default,Spike,0,0,0,,Привет!\n"))
	f.Add([]byte("1\n00:00:01,000 --> 00:00:03,000\nSpike: Hello\n"))
	f.Add([]byte("WEBVTT\n\n00:00:01.000 --> 00:00:02.500\nLine 1\n"))
	f.Add([]byte("{24}{72}MicroDVD cue\n"))
	f.Add([]byte("\xEF\xBB\xBFstart_ms,end_ms,speaker,text\n1000,2500,Jet,Текст\n"))
	f.Add([]byte{})
	f.Add([]byte{0xff, 0xfe, 0x00, 0x01, 0x02})

	presets := BuiltinPresets()
	f.Fuzz(func(_ *testing.T, data []byte) {
		res, err := Parse(data, "auto")
		if err == nil && len(res.Cues) > 0 {
			_ = ExportSRT(res.Cues, true)
			_ = ExportASS("Fuzz", res.Cues, presets[0].Style)
		}
	})
}
