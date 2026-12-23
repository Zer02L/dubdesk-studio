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

func TestBuiltinPresetsDefaultStyle(t *testing.T) {
	presets := BuiltinPresets()
	if len(presets) != 5 {
		t.Fatalf("expected 5 builtin presets, got %d", len(presets))
	}

	def := presets[0]
	if def.ID != "preset-default" || def.Name != "По умолчанию" || !def.BuiltIn {
		t.Fatalf("unexpected default preset header: %+v", def)
	}

	st := def.Style
	if st.TextColorFromActor == nil || !*st.TextColorFromActor {
		t.Fatalf("expected TextColorFromActor=true, got %v", st.TextColorFromActor)
	}
	if st.ShadowColorFromActor == nil || *st.ShadowColorFromActor {
		t.Fatalf("expected ShadowColorFromActor=false, got %v", st.ShadowColorFromActor)
	}

	want := SubtitleStyle{
		FontFamily:            "Montserrat",
		FontSize:              31,
		FontWeight:            700,
		LetterSpacing:         0.3,
		LineHeight:            1.35,
		TextColor:             "#deddda",
		TextColorFromActor:    st.TextColorFromActor,
		TextAlign:             "center",
		BottomOffset:          9,
		MaxWidthPercent:       78,
		ShowSpeakerName:       false,
		SpeakerColorFromTrack: false,
		ShowSecondaryLang:     false,
		OutlineEnabled:        true,
		OutlineWidth:          2,
		OutlineColor:          "#0D0F13",
		ShadowEnabled:         false,
		ShadowColor:           "#ff7800",
		ShadowColorFromActor:  st.ShadowColorFromActor,
		ShadowOpacity:         0.95,
		ShadowOffsetX:         1,
		ShadowOffsetY:         2,
		ShadowBlur:            8,
		BgMode:                "box",
		BgColor:               "#000000",
		BgOpacity:             0.9,
		BgPaddingX:            12,
		BgPaddingY:            6,
		BgRadius:              4,
		BgBlur:                0,
	}
	if st != want {
		t.Fatalf("default style mismatch:\ngot:  %+v\nwant: %+v", st, want)
	}

	wantRest := []string{"preset-anime", "preset-cinema", "preset-streaming", "preset-teleprompter"}
	for i, id := range wantRest {
		if presets[i+1].ID != id {
			t.Fatalf("presets[%d].ID = %q, want %q", i+1, presets[i+1].ID, id)
		}
	}
}

func TestParseSRTFiltersNonSpeakerColonPrefixes(t *testing.T) {
	srt := strings.Join([]string{
		"1",
		"00:00:01,000 --> 00:00:03,000",
		"Глава 5: «Фантом»",
		"",
		"2",
		"00:00:04,000 --> 00:00:06,000",
		"ДАЛЕЕ: Глава 6",
		"",
		"3",
		"00:00:07,000 --> 00:00:09,000",
		"Развеять их просто:",
		"",
		"4",
		"00:00:10,000 --> 00:00:12,000",
		"Фрирен сказала: привет",
		"",
		"5",
		"00:00:13,000 --> 00:00:15,000",
		"Spike: Привет, Джет!",
		"",
		"6",
		"00:00:16,000 --> 00:00:18,000",
		"Spike Spiegel: Я дома.",
		"",
	}, "\n")

	res, err := Parse([]byte(srt), "utf-8")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cues) != 6 {
		t.Fatalf("expected 6 cues, got %d: %+v", len(res.Cues), res.Cues)
	}
	for i, wantText := range []string{"Глава 5: «Фантом»", "ДАЛЕЕ: Глава 6", "Развеять их просто:", "Фрирен сказала: привет"} {
		if res.Cues[i].Speaker != "" || res.Cues[i].Text != wantText {
			t.Fatalf("cue %d: got speaker=%q text=%q, want speaker=\"\" text=%q", i, res.Cues[i].Speaker, res.Cues[i].Text, wantText)
		}
	}
	if res.Cues[4].Speaker != "Spike" || res.Cues[4].Text != "Привет, Джет!" {
		t.Fatalf("cue 4: unexpected speaker/text: %+v", res.Cues[4])
	}
	if res.Cues[5].Speaker != "Spike Spiegel" || res.Cues[5].Text != "Я дома." {
		t.Fatalf("cue 5: unexpected speaker/text: %+v", res.Cues[5])
	}
}

func TestExtractASSSourceMetrics(t *testing.T) {
	ass1080 := strings.Join([]string{
		"[Script Info]",
		"ScriptType: v4.00+",
		"PlayResX: 1920",
		"PlayResY: 1080",
		"[V4+ Styles]",
		"Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding",
		"Style: Основной-сверху,Tahoma,66,&H00FFFFFF,&H000000FF,&H00000000,&H96000000,0,0,0,0,100,100,0,0,1,2,2,8,30,30,60,204",
		"Style: Основной,Tahoma,66,&H00FFFFFF,&H000000FF,&H00000000,&H96000000,0,0,0,0,100,100,0,0,1,2,2,2,30,30,60,204",
		"[Events]",
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
		"Dialogue: 0,0:00:01.00,0:00:03.00,Основной,Фрирен,0,0,0,,Привет.",
	}, "\n")

	m1080 := ExtractASSSourceMetrics([]byte(ass1080))
	if m1080 == nil {
		t.Fatal("expected non-nil metrics for 1080p ASS")
	}
	if m1080.PlayResY != 1080 || m1080.FontSize != 66 || m1080.MarginV != 60 || m1080.DubDeskSize != 37 || m1080.BottomOffset != 5.5 || m1080.LineHeight != 1.22 {
		t.Fatalf("unexpected 1080p ASS metrics: %+v", m1080)
	}

	ass720 := strings.Join([]string{
		"[Script Info]",
		"PlayResY: 720",
		"[V4+ Styles]",
		"Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding",
		"Style: Default,Arial,44,&H00FFFFFF,&H000000FF,&H00000000,&H96000000,0,0,0,0,100,100,0,0,1,2,2,2,30,30,36,204",
	}, "\n")

	m720 := ExtractASSSourceMetrics([]byte(ass720))
	if m720 == nil {
		t.Fatal("expected non-nil metrics for 720p ASS")
	}
	if m720.PlayResY != 720 || m720.FontSize != 66 || m720.MarginV != 54 || m720.DubDeskSize != 37 || m720.BottomOffset != 5.0 {
		t.Fatalf("unexpected 720p ASS metrics: %+v", m720)
	}

	plainSRT := "1\n00:00:01,000 --> 00:00:03,000\nПривет, мир!\n"
	if got := ExtractASSSourceMetrics([]byte(plainSRT)); got != nil {
		t.Fatalf("expected nil metrics for SRT, got %+v", got)
	}

	st := BuiltinPresets()[0].Style
	st.BottomOffset = 0.5
	exported := ExportASS("SubOffset", []Cue{{StartMs: 0, EndMs: 1000, Text: "Тест"}}, st)
	if !strings.Contains(exported, ",2,60,60,5,1") {
		t.Fatalf("expected ExportASS MarginV=5 for BottomOffset=0.5, got:\n%s", exported)
	}
}

func TestBuiltinPresetCinemaStyle(t *testing.T) {
	presets := BuiltinPresets()
	cinema := presets[2]
	if cinema.ID != "preset-cinema" || cinema.Name != "Кинотеатр" || !cinema.BuiltIn {
		t.Fatalf("unexpected cinema preset header: %+v", cinema)
	}

	st := cinema.Style
	if st.TextColorFromActor == nil || !*st.TextColorFromActor {
		t.Fatalf("expected TextColorFromActor=true, got %v", st.TextColorFromActor)
	}
	if st.ShadowColorFromActor == nil || *st.ShadowColorFromActor {
		t.Fatalf("expected ShadowColorFromActor=false, got %v", st.ShadowColorFromActor)
	}
	if st.MatchOriginalVideo == nil || !*st.MatchOriginalVideo {
		t.Fatalf("expected MatchOriginalVideo=true, got %v", st.MatchOriginalVideo)
	}

	want := SubtitleStyle{
		FontFamily:            "Montserrat",
		FontSize:              26,
		FontWeight:            700,
		LetterSpacing:         0.3,
		LineHeight:            1.22,
		TextColor:             "#deddda",
		TextColorFromActor:    st.TextColorFromActor,
		TextAlign:             "center",
		BottomOffset:          7,
		MaxWidthPercent:       96,
		ShowSpeakerName:       false,
		SpeakerColorFromTrack: false,
		ShowSecondaryLang:     false,
		OutlineEnabled:        true,
		OutlineWidth:          2,
		OutlineColor:          "#0D0F13",
		ShadowEnabled:         false,
		ShadowColor:           "#ff7800",
		ShadowColorFromActor:  st.ShadowColorFromActor,
		ShadowOpacity:         0.95,
		ShadowOffsetX:         1,
		ShadowOffsetY:         2,
		ShadowBlur:            8,
		BgMode:                "box",
		BgColor:               "#000000",
		BgOpacity:             0.95,
		BgPaddingX:            12,
		BgPaddingY:            6,
		BgRadius:              4,
		BgBlur:                0,
		MatchOriginalVideo:    st.MatchOriginalVideo,
	}
	if st != want {
		t.Fatalf("cinema style mismatch:\ngot:  %+v\nwant: %+v", st, want)
	}
}
