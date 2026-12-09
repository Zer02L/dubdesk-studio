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

func TestParseASSSkipsNonSpeechAndCleansGenericSpeakers(t *testing.T) {
	ass := strings.Join([]string{
		"[Script Info]",
		"ScriptType: v4.00+",
		"[Events]",
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
		"Dialogue: 0,0:00:01.00,0:00:03.00,Oform,,0,0,0,,Фоновая надпись",
		"Dialogue: 0,0:00:04.00,0:00:06.00,Signs,,0,0,0,,Title Card",
		"Dialogue: 0,0:00:07.00,0:00:09.00,Box,,0,0,0,,BOXED",
		"Dialogue: 0,0:00:10.00,0:00:12.00,Приемы,,0,0,0,,Bankai",
		"Dialogue: 0,0:00:13.00,0:00:15.00,Default,Надпись,0,0,0,,Магазин 24",
		"Dialogue: 0,0:00:16.00,0:00:18.00,Default,Оформа,0,0,0,,Вывеска",
		"Dialogue: 0,0:00:19.00,0:00:21.00,Default,sign,0,0,0,,Door Sign",
		"Dialogue: 0,0:00:22.00,0:00:24.00,Default,,0,0,0,,{\\p1}m 0 0 l 100 0 100 100{\\p0}",
		"Dialogue: 0,0:00:25.00,0:00:27.00,Default,*Default,0,0,0,,Обычная реплика без актёра",
		"Dialogue: 0,0:00:28.00,0:00:30.00,Default,Минэ́ Я́цка,0,0,0,,Привет, мир!",
	}, "\n")

	res, err := Parse([]byte(ass), "utf-8")
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if len(res.Cues) != 2 {
		t.Fatalf("expected 2 speech cues (signs/drawings skipped), got %d: %+v", len(res.Cues), res.Cues)
	}
	if res.Cues[0].Speaker != "" || res.Cues[0].Text != "Обычная реплика без актёра" {
		t.Fatalf("expected *Default speaker cleared, got %+v", res.Cues[0])
	}
	if res.Cues[1].Speaker != "Минэ́ Я́цка" {
		t.Fatalf("expected second speaker preserved before clean, got %+v", res.Cues[1])
	}

	cases := []struct {
		in      string
		want    string
		gender  string
		generic bool
	}{
		{"растение м", "Растение (М)", "male", true},
		{"охранник1", "Охранник 1", "", true},
		{"ж1", "Женщина 1", "female", true},
		{"Минэ́ Я́цка", "Минэ Яцка", "", false},
	}
	for _, tc := range cases {
		gotName, gotGender, gotGeneric := CleanSpeakerLabel(tc.in)
		if gotName != tc.want || gotGender != tc.gender || gotGeneric != tc.generic {
			t.Fatalf("CleanSpeakerLabel(%q) = (%q,%q,%v), want (%q,%q,%v)", tc.in, gotName, gotGender, gotGeneric, tc.want, tc.gender, tc.generic)
		}
	}
}
