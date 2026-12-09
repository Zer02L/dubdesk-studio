package subtitles

import (
	"encoding/csv"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ParseResult holds parsed subtitle cues plus detected format and text encoding.
type ParseResult struct {
	Format   string `json:"format"`
	Encoding string `json:"encoding"`
	Cues     []Cue  `json:"cues"`
}

var (
	assTagRe       = regexp.MustCompile(`\{\\[^}]*\}`)
	assDrawingRe   = regexp.MustCompile(`\{[^}]*\\p[1-9](?:[^a-zA-Z]|$)`)
	htmlTagRe      = regexp.MustCompile(`<[^>]+>`)
	timingLineRe   = regexp.MustCompile(`^((?:\d{1,2}:)?\d{1,2}:\d{2}(?:[.,]\d{1,3})?)\s*-->\s*((?:\d{1,2}:)?\d{1,2}:\d{2}(?:[.,]\d{1,3})?)`)
	microDvdRe     = regexp.MustCompile(`^\{(\d+)\}\{(\d+)\}(.+)$`)
	speakerColonRe = regexp.MustCompile(`(?s)^([A-Za-zА-Яа-яЁё0-9 _.-]{2,26}):\s+(.+)$`)
	speakerBrackRe = regexp.MustCompile(`(?s)^\[([A-Za-zА-Яа-яЁё0-9 _.-]{2,26})\]\s*(.+)$`)
	subAdRe        = regexp.MustCompile(`(?i)(opensubtitles\.(org|com)|tryray\.app|advertise your product|support us and become vip|sync and corrections by|subtitles by\s+www\.|api\.opensubtitles)`)
	digitsOnlyRe   = regexp.MustCompile(`^\d+$`)
)

// Parse decodes raw subtitle bytes (auto-detecting UTF-8, UTF-16, or Windows-1251)
// and parses ASS/SSA, SRT, WebVTT, MicroDVD, or CSV without any 450-cue cap.
func Parse(raw []byte, encodingHint string) (ParseResult, error) {
	text, enc, err := DecodeBytes(raw, encodingHint)
	if err != nil {
		return ParseResult{}, err
	}

	lower := strings.ToLower(text)
	if strings.Contains(lower, "[events]") && strings.Contains(lower, "dialogue:") {
		cues := filterAdCues(parseASS(text))
		if len(cues) > 0 {
			return ParseResult{Format: "ass", Encoding: enc, Cues: cues}, nil
		}
	}

	if strings.HasPrefix(strings.TrimSpace(lower), "webvtt") || timingLineRe.MatchString(firstTimingCandidate(text)) || hasTimingLine(text) {
		format := "srt"
		if strings.HasPrefix(strings.TrimSpace(lower), "webvtt") {
			format = "vtt"
		}
		cues := filterAdCues(parseSRTorVTT(text))
		if len(cues) > 0 {
			return ParseResult{Format: format, Encoding: enc, Cues: cues}, nil
		}
	}

	if cues := filterAdCues(parseMicroDVD(text)); len(cues) > 0 {
		return ParseResult{Format: "microdvd", Encoding: enc, Cues: cues}, nil
	}

	if cues := filterAdCues(parseCSV(text)); len(cues) > 0 {
		return ParseResult{Format: "csv", Encoding: enc, Cues: cues}, nil
	}

	return ParseResult{Format: "unknown", Encoding: enc, Cues: []Cue{}}, nil
}

func firstTimingCandidate(s string) string {
	for _, line := range strings.Split(s, "\n") {
		t := cleanBiDi(line)
		if t != "" {
			return t
		}
	}
	return ""
}

func hasTimingLine(s string) bool {
	for _, line := range strings.Split(s, "\n") {
		if timingLineRe.MatchString(cleanBiDi(line)) {
			return true
		}
	}
	return false
}

func parseASS(content string) []Cue {
	lines := strings.Split(content, "\n")
	var formatCols []string
	var results []Cue
	inEvents := false

	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, ";") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			inEvents = strings.EqualFold(trimmed, "[events]")
			continue
		}

		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "format:") && (inEvents || strings.Contains(lower, "start")) {
			rawCols := strings.Split(trimmed[len("Format:"):], ",")
			formatCols = make([]string, len(rawCols))
			for i, col := range rawCols {
				formatCols[i] = strings.ToLower(strings.TrimSpace(col))
			}
			continue
		}

		if strings.HasPrefix(lower, "dialogue:") {
			rest := strings.TrimSpace(trimmed[len("Dialogue:"):])
			colCount := len(formatCols)
			if colCount == 0 {
				colCount = 10
			}
			parts := strings.SplitN(rest, ",", colCount)
			if len(parts) < 3 {
				continue
			}

			startIdx := indexOfCol(formatCols, "start", 1)
			endIdx := indexOfCol(formatCols, "end", 2)
			styleIdx := indexOfCol(formatCols, "style", 3)
			nameIdx := indexOfCol(formatCols, "name", 4)
			textIdx := indexOfCol(formatCols, "text", len(parts)-1)

			if startIdx >= len(parts) || endIdx >= len(parts) || textIdx >= len(parts) {
				continue
			}

			startMs := parseTimestampMs(parts[startIdx])
			endMs := parseTimestampMs(parts[endIdx])
			if endMs <= startMs {
				continue
			}

			speaker := ""
			if nameIdx >= 0 && nameIdx < len(parts) {
				speaker = strings.Join(strings.Fields(parts[nameIdx]), " ")
				if strings.EqualFold(speaker, "default") || strings.EqualFold(speaker, "*default") {
					speaker = ""
				}
			}
			styleName := ""
			if styleIdx >= 0 && styleIdx < len(parts) {
				styleName = strings.TrimSpace(parts[styleIdx])
			}

			if assDrawingRe.MatchString(parts[textIdx]) || IsNonSpeechSpeaker(speaker) || IsNonSpeechStyle(styleName) {
				continue
			}

			text := stripSubtitleMarkup(parts[textIdx])
			if text == "" {
				continue
			}

			results = append(results, Cue{
				StartMs:   startMs,
				EndMs:     endMs,
				Text:      text,
				Speaker:   speaker,
				StyleName: styleName,
				RawASS:    trimmed,
			})
		}
	}

	sortCues(results)
	return results
}

func indexOfCol(cols []string, target string, fallback int) int {
	for i, col := range cols {
		if col == target {
			return i
		}
	}
	return fallback
}

func parseSRTorVTT(content string) []Cue {
	rawLines := strings.Split(content, "\n")
	var results []Cue

	i := 0
	for i < len(rawLines) {
		cleaned := cleanBiDi(rawLines[i])
		matches := timingLineRe.FindStringSubmatch(cleaned)
		if matches == nil {
			i++
			continue
		}

		startMs := parseTimestampMs(matches[1])
		endMs := parseTimestampMs(matches[2])
		i++

		var bodyLines []string
		for i < len(rawLines) {
			next := cleanBiDi(rawLines[i])
			if next == "" {
				i++
				break
			}
			if timingLineRe.MatchString(next) {
				break
			}
			if digitsOnlyRe.MatchString(next) && i+1 < len(rawLines) && timingLineRe.MatchString(cleanBiDi(rawLines[i+1])) {
				i++
				break
			}
			bodyLines = append(bodyLines, next)
			i++
		}

		text := stripSubtitleMarkup(strings.Join(bodyLines, "\n"))
		if text == "" || endMs <= startMs {
			continue
		}

		speaker, cleanedText := extractSpeakerPrefix(text)
		results = append(results, Cue{
			StartMs: startMs,
			EndMs:   endMs,
			Text:    cleanedText,
			Speaker: speaker,
		})
	}

	sortCues(results)
	return results
}

func parseMicroDVD(content string) []Cue {
	const fps = 23.976
	var results []Cue
	for _, rawLine := range strings.Split(content, "\n") {
		m := microDvdRe.FindStringSubmatch(strings.TrimSpace(rawLine))
		if m == nil {
			continue
		}
		startF, err1 := strconv.ParseInt(m[1], 10, 64)
		endF, err2 := strconv.ParseInt(m[2], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		startMs := int64(math.Round((float64(startF) / fps) * 1000.0))
		endMs := int64(math.Round((float64(endF) / fps) * 1000.0))
		text := stripSubtitleMarkup(strings.ReplaceAll(m[3], "|", "\n"))
		if text != "" && endMs > startMs {
			results = append(results, Cue{
				StartMs: startMs,
				EndMs:   endMs,
				Text:    text,
			})
		}
	}
	sortCues(results)
	return results
}

func parseCSV(content string) []Cue {
	r := csv.NewReader(strings.NewReader(content))
	r.FieldsPerRecord = -1
	var results []Cue
	rowIdx := 0
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(rec) < 3 {
			continue
		}
		if rowIdx == 0 && (strings.Contains(strings.ToLower(rec[0]), "#") || strings.Contains(strings.ToLower(rec[1]), "нач") || strings.Contains(strings.ToLower(rec[1]), "start")) {
			rowIdx++
			continue
		}
		rowIdx++

		var startStr, endStr, speaker, text, secondary string
		if len(rec) >= 8 {
			// DubDesk CSV format: #, Start, End, Duration, Character, Actor, Status, Text, Secondary, Note
			startStr = rec[1]
			endStr = rec[2]
			speaker = strings.TrimSpace(rec[4])
			text = strings.TrimSpace(rec[7])
			if len(rec) >= 9 {
				secondary = strings.TrimSpace(rec[8])
			}
		} else {
			startStr = rec[0]
			endStr = rec[1]
			text = strings.TrimSpace(rec[2])
			if len(rec) >= 4 {
				speaker = strings.TrimSpace(rec[3])
			}
		}

		startMs := parseTimestampMs(startStr)
		endMs := parseTimestampMs(endStr)
		if text != "" && endMs > startMs {
			results = append(results, Cue{
				StartMs:       startMs,
				EndMs:         endMs,
				Text:          text,
				SecondaryText: secondary,
				Speaker:       speaker,
			})
		}
	}
	sortCues(results)
	return results
}

func extractSpeakerPrefix(text string) (string, string) {
	if m := speakerColonRe.FindStringSubmatch(text); m != nil && !strings.Contains(m[1], "http") {
		return strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
	}
	if m := speakerBrackRe.FindStringSubmatch(text); m != nil {
		return strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
	}
	return "", text
}

func parseTimestampMs(raw string) int64 {
	cleaned := strings.ReplaceAll(strings.TrimSpace(raw), ",", ".")
	parts := strings.Split(cleaned, ":")
	switch len(parts) {
	case 3:
		h, _ := strconv.ParseFloat(parts[0], 64)
		m, _ := strconv.ParseFloat(parts[1], 64)
		s, _ := strconv.ParseFloat(parts[2], 64)
		return int64(math.Round((h*3600 + m*60 + s) * 1000))
	case 2:
		m, _ := strconv.ParseFloat(parts[0], 64)
		s, _ := strconv.ParseFloat(parts[1], 64)
		return int64(math.Round((m*60 + s) * 1000))
	default:
		s, _ := strconv.ParseFloat(cleaned, 64)
		return int64(math.Round(s * 1000))
	}
}

func cleanBiDi(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\u200E' || r == '\u200F' || (r >= '\u202A' && r <= '\u202E') || (r >= '\u2066' && r <= '\u2069') || r == '\uFEFF' {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func stripSubtitleMarkup(text string) string {
	s := cleanBiDi(text)
	s = assTagRe.ReplaceAllString(s, "")
	s = htmlTagRe.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, `\N`, "\n")
	s = strings.ReplaceAll(s, `\n`, "\n")
	return strings.TrimSpace(s)
}

func filterAdCues(cues []Cue) []Cue {
	out := make([]Cue, 0, len(cues))
	for _, c := range cues {
		if subAdRe.MatchString(c.Text) {
			continue
		}
		out = append(out, c)
	}
	return out
}

func sortCues(cues []Cue) {
	sort.SliceStable(cues, func(i, j int) bool {
		return cues[i].StartMs < cues[j].StartMs
	})
}
