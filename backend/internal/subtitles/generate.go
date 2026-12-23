package subtitles

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// ExportASS generates an ASS v4+ script matching SubtitleStyle and sorted cues.
func ExportASS(title string, cues []Cue, style SubtitleStyle) string {
	sorted := sortedCopy(cues)
	fontName := ResolveAssFontName(style.FontFamily)
	fontSize := int(math.Round(float64(style.FontSize) * 1.9))
	if fontSize <= 0 {
		fontSize = 53
	}
	boldFlag := 0
	if style.FontWeight >= 600 {
		boldFlag = -1
	}

	primaryColor := hexToAssColor(style.TextColor, 1)
	var outlineColor, backColor string
	borderStyle := 1
	outlineWidth := 0.0
	if style.BgMode != "" && style.BgMode != "none" {
		borderStyle = 3
		outlineColor = hexToAssColor(style.BgColor, style.BgOpacity)
		backColor = hexToAssColor(style.BgColor, style.BgOpacity)
		outlineWidth = math.Max(4, math.Round(style.BgPaddingY*0.8))
	} else {
		outlineAlpha := 0.0
		if style.OutlineEnabled {
			outlineAlpha = 1.0
			outlineWidth = style.OutlineWidth
		}
		shadowAlpha := 0.0
		if style.ShadowEnabled {
			shadowAlpha = style.ShadowOpacity
		}
		outlineColor = hexToAssColor(style.OutlineColor, outlineAlpha)
		backColor = hexToAssColor(style.ShadowColor, shadowAlpha)
	}

	shadow := 0.0
	if style.ShadowEnabled {
		shadow = math.Round(math.Hypot(style.ShadowOffsetX, style.ShadowOffsetY))
	}
	alignment := 2
	switch strings.ToLower(style.TextAlign) {
	case "left":
		alignment = 1
	case "right":
		alignment = 3
	}
	bottomPct := style.BottomOffset
	switch {
	case bottomPct < 0:
		bottomPct = 8
	case bottomPct > 40:
		bottomPct = math.Min(35, math.Max(0, math.Round(bottomPct*0.25*2)/2))
	case bottomPct > 35:
		bottomPct = 35
	default:
		bottomPct = math.Round(bottomPct*2) / 2
	}
	marginV := int(math.Round((bottomPct / 100.0) * 1080.0))

	var b strings.Builder
	fmt.Fprintf(&b, "[Script Info]\nTitle: %s\nScriptType: v4.00+\nPlayResX: 1920\nPlayResY: 1080\nScaledBorderAndShadow: yes\n\n", strings.ReplaceAll(title, "\n", " "))
	b.WriteString("[V4+ Styles]\n")
	b.WriteString("Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	fmt.Fprintf(
		&b,
		"Style: Default,%s,%d,%s,&H000000FF,%s,%s,%d,0,0,0,100,100,%.2f,0,%d,%.1f,%.0f,%d,60,60,%d,1\n\n",
		fontName, fontSize, primaryColor, outlineColor, backColor,
		boldFlag, style.LetterSpacing, borderStyle, outlineWidth, shadow, alignment, marginV,
	)
	b.WriteString("[Events]\n")
	b.WriteString("Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")

	for _, c := range sorted {
		speaker := strings.ReplaceAll(c.Speaker, ",", " ")
		if speaker == "" {
			speaker = "Unknown"
		}
		safeText := strings.ReplaceAll(strings.ReplaceAll(c.Text, "\r", ""), "\n", `\N`)
		if style.ShowSecondaryLang && strings.TrimSpace(c.SecondaryText) != "" {
			sec := strings.ReplaceAll(strings.ReplaceAll(c.SecondaryText, "\r", ""), "\n", `\N`)
			safeText += `\N` + sec
		}
		fmt.Fprintf(&b, "Dialogue: 0,%s,%s,Default,%s,0,0,0,,%s\n", formatAssTimeMs(c.StartMs), formatAssTimeMs(c.EndMs), speaker, safeText)
	}
	return b.String()
}

// ExportSRT generates a standard SubRip file.
func ExportSRT(cues []Cue, includeSpeakerPrefix bool) string {
	sorted := sortedCopy(cues)
	var b strings.Builder
	for i, c := range sorted {
		body := c.Text
		if includeSpeakerPrefix && c.Speaker != "" {
			body = c.Speaker + ": " + body
		}
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", i+1, formatSrtTimeMs(c.StartMs), formatSrtTimeMs(c.EndMs), body)
	}
	return b.String()
}

// ExportVTT generates a WebVTT file.
func ExportVTT(cues []Cue, includeSpeakerPrefix bool) string {
	sorted := sortedCopy(cues)
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for _, c := range sorted {
		body := c.Text
		if includeSpeakerPrefix && c.Speaker != "" {
			body = c.Speaker + ": " + body
		}
		fmt.Fprintf(&b, "%s --> %s\n%s\n\n", formatVttTimeMs(c.StartMs), formatVttTimeMs(c.EndMs), body)
	}
	return b.String()
}

// ExportCSV generates a UTF-8 BOM CSV casting script compatible with Excel Cyrillic.
func ExportCSV(cues []Cue) ([]byte, error) {
	sorted := sortedCopy(cues)
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})

	w := csv.NewWriter(&buf)
	header := []string{"#", "Начало", "Конец", "Длительность (с)", "Персонаж", "Актёр озвучки", "Статус дубля", "Текст (основной)", "Текст (оригинал)", "Заметка"}
	if err := w.Write(header); err != nil {
		return nil, err
	}

	for i, c := range sorted {
		statusLabel := "Ожидает"
		switch c.Status {
		case "approved":
			statusLabel = "Утверждён"
		case "recorded":
			statusLabel = "Записан"
		}
		speaker := c.Speaker
		if speaker == "" {
			speaker = "Не назначен"
		}
		actor := c.ActorName
		if actor == "" {
			actor = "Не распределено"
		}
		durSec := float64(max(0, c.EndMs-c.StartMs)) / 1000.0
		row := []string{
			strconv.Itoa(i + 1),
			formatHumanTimecodeMs(c.StartMs),
			formatHumanTimecodeMs(c.EndMs),
			fmt.Sprintf("%.2f", durSec),
			speaker,
			actor,
			statusLabel,
			c.Text,
			c.SecondaryText,
			c.ReviewNote,
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sortedCopy(cues []Cue) []Cue {
	out := make([]Cue, len(cues))
	copy(out, cues)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].StartMs < out[j].StartMs
	})
	return out
}

func hexToAssColor(hex string, opacity float64) string {
	clean := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(clean) != 6 {
		clean = "FFFFFF"
	}
	r := strings.ToUpper(clean[0:2])
	g := strings.ToUpper(clean[2:4])
	b := strings.ToUpper(clean[4:6])
	clamped := math.Max(0, math.Min(1, opacity))
	alphaByte := int(math.Round((1.0 - clamped) * 255.0))
	return fmt.Sprintf("&H%02X%s%s%s", alphaByte, b, g, r)
}

func formatAssTimeMs(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	h := ms / 3600000
	m := (ms % 3600000) / 60000
	s := (ms % 60000) / 1000
	cs := (ms % 1000) / 10
	return fmt.Sprintf("%d:%02d:%02d.%02d", h, m, s, cs)
}

func formatSrtTimeMs(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	h := ms / 3600000
	m := (ms % 3600000) / 60000
	s := (ms % 60000) / 1000
	rem := ms % 1000
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, rem)
}

func formatVttTimeMs(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	h := ms / 3600000
	m := (ms % 3600000) / 60000
	s := (ms % 60000) / 1000
	rem := ms % 1000
	return fmt.Sprintf("%02d:%02d:%02d.%03d", h, m, s, rem)
}

func formatHumanTimecodeMs(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	h := ms / 3600000
	m := (ms % 3600000) / 60000
	s := (ms % 60000) / 1000
	cs := (ms % 1000) / 10
	if h > 0 {
		return fmt.Sprintf("%02d:%02d:%02d.%02d", h, m, s, cs)
	}
	return fmt.Sprintf("%02d:%02d.%02d", m, s, cs)
}
