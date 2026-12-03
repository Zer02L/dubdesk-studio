package export

import (
	"errors"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
)

// ProjectExport describes a self-contained project snapshot using relative POSIX paths only.
type ProjectExport struct {
	Title          string
	FPSNum         int64
	FPSDen         int64
	DurationMs     int64
	VideoRelPath   string // e.g., "media/source.mkv"
	MERelPath      string // e.g., "media/me_instrumental.flac"
	SampleRate     int64
	Cues           []CueExport
	Tracks         []TrackExport
}

// CueExport describes one cue line for REAPER markers/regions/notes and OTIO markers.
type CueExport struct {
	ID        string
	StartMs   int64
	EndMs     int64
	Character string
	Actor     string
	Text      string
	ColorHex  string
}

// TrackExport describes one audio track or stem lane in REAPER / OTIO.
type TrackExport struct {
	Name     string
	ColorHex string
	Volume   float64
	Muted    bool
	Solo     bool
	Items    []ItemExport
}

// ItemExport describes one wave/audio clip positioned on the timeline.
type ItemExport struct {
	Name       string
	RelPath    string // relative POSIX path e.g. "stems/session_1/a1_t1.wav"
	PositionMs int64
	LengthMs   int64
	OffsetMs   int64 // source start offset (SOFFS)
	Volume     float64
	ColorHex   string
}

// RGBHexToReaperColor converts "#RRGGBB" to REAPER's 0x01BBGGRR integer color format.
func RGBHexToReaperColor(hex string) int {
	clean := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(clean) != 6 {
		return 0
	}
	r, err1 := strconv.ParseInt(clean[0:2], 16, 32)
	g, err2 := strconv.ParseInt(clean[2:4], 16, 32)
	b, err3 := strconv.ParseInt(clean[4:6], 16, 32)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0
	}
	return 0x01000000 | (int(b) << 16) | (int(g) << 8) | int(r)
}

// ValidateExportPaths guarantees every non-empty media/stem path is a portable relative POSIX path.
func ValidateExportPaths(proj ProjectExport) error {
	check := func(p string) error {
		if p == "" {
			return nil
		}
		if strings.ContainsRune(p, '\\') || strings.HasPrefix(p, "/") {
			return fmt.Errorf("export: path %q must be relative POSIX", p)
		}
		if len(p) >= 2 && p[1] == ':' {
			return fmt.Errorf("export: path %q must not include drive letter", p)
		}
		cleaned := path.Clean(p)
		if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
			return fmt.Errorf("export: path %q escapes project root", p)
		}
		return nil
	}
	if err := check(proj.VideoRelPath); err != nil {
		return err
	}
	if err := check(proj.MERelPath); err != nil {
		return err
	}
	for _, tr := range proj.Tracks {
		for _, it := range tr.Items {
			if err := check(it.RelPath); err != nil {
				return err
			}
		}
	}
	return nil
}

// GenerateRPP builds a REAPER .RPP project (UTF-8 without BOM) with exact rational FPS,
// 0x01BBGGRR colors, relative POSIX file references, markers/regions, and HeDa Notes empty items.
func GenerateRPP(proj ProjectExport) (string, error) {
	if err := ValidateExportPaths(proj); err != nil {
		return "", err
	}
	fpsNum := proj.FPSNum
	fpsDen := proj.FPSDen
	if fpsNum <= 0 || fpsDen <= 0 {
		fpsNum = 24000
		fpsDen = 1001
	}
	fps := float64(fpsNum) / float64(fpsDen)
	sr := proj.SampleRate
	if sr <= 0 {
		sr = 48000
	}

	var b strings.Builder
	b.WriteString("<REAPER_PROJECT 0.1 \"7.0\" 1700000000\n")
	b.WriteString("  RIPPLE 0\n")
	b.WriteString("  GROUPOVERRIDE 0 0 0\n")
	b.WriteString("  AUTOXFADE 129\n")
	fmt.Fprintf(&b, "  SAMPLERATE %d 0 0\n", sr)
	fmt.Fprintf(&b, "  PROJRATE %.9f 0 0\n", fps)
	b.WriteString("  LOCK 1\n")

	sortedCues := make([]CueExport, len(proj.Cues))
	copy(sortedCues, proj.Cues)
	sort.SliceStable(sortedCues, func(i, j int) bool {
		return sortedCues[i].StartMs < sortedCues[j].StartMs
	})

	for idx, cue := range sortedCues {
		startSec := float64(cue.StartMs) / 1000.0
		endSec := float64(max(cue.EndMs, cue.StartMs+100)) / 1000.0
		label := strings.ReplaceAll(cue.Character+": "+cue.Text, `"`, `'`)
		label = strings.ReplaceAll(label, "\n", " ")
		color := RGBHexToReaperColor(cue.ColorHex)
		// Region (is_region=1) marks both start and end for each cue.
		fmt.Fprintf(&b, "  MARKER %d %.6f %q 1 %d 1 B\n", idx+1, startSec, label, color)
		fmt.Fprintf(&b, "  MARKER %d %.6f \"\" 1 0 1 R\n", idx+1, endSec)
	}

	// Track 1: Video Reference
	if proj.VideoRelPath != "" {
		durSec := float64(max(proj.DurationMs, 1000)) / 1000.0
		b.WriteString("  <TRACK\n")
		b.WriteString("    NAME \"Video Reference\"\n")
		fmt.Fprintf(&b, "    PEAKCOL %d\n", RGBHexToReaperColor("#64748B"))
		b.WriteString("    VOLPAN 1 0 -1 -1 1\n")
		b.WriteString("    MUTESOLO 1 0 0\n")
		b.WriteString("    <ITEM\n")
		b.WriteString("      POSITION 0\n")
		fmt.Fprintf(&b, "      LENGTH %.6f\n", durSec)
		b.WriteString("      NAME \"Video Reference\"\n")
		b.WriteString("      <SOURCE VIDEO\n")
		fmt.Fprintf(&b, "        FILE %q\n", proj.VideoRelPath)
		b.WriteString("      >\n")
		b.WriteString("    >\n")
		b.WriteString("  >\n")
	}

	// Track 2: M&E / Original Instrumental
	if proj.MERelPath != "" {
		durSec := float64(max(proj.DurationMs, 1000)) / 1000.0
		b.WriteString("  <TRACK\n")
		b.WriteString("    NAME \"M&E / Original\"\n")
		fmt.Fprintf(&b, "    PEAKCOL %d\n", RGBHexToReaperColor("#14B8A6"))
		b.WriteString("    VOLPAN 1 0 -1 -1 1\n")
		b.WriteString("    MUTESOLO 0 0 0\n")
		b.WriteString("    <ITEM\n")
		b.WriteString("      POSITION 0\n")
		fmt.Fprintf(&b, "      LENGTH %.6f\n", durSec)
		b.WriteString("      NAME \"M&E Instrumental\"\n")
		fmt.Fprintf(&b, "      <SOURCE %s\n", reaperSourceKind(proj.MERelPath))
		fmt.Fprintf(&b, "        FILE %q\n", proj.MERelPath)
		b.WriteString("      >\n")
		b.WriteString("    >\n")
		b.WriteString("  >\n")
	}

	// Track 3: Dialogue Notes (Empty Items with <NOTES> for HeDa Notes Reader)
	if len(sortedCues) > 0 {
		b.WriteString("  <TRACK\n")
		b.WriteString("    NAME \"Dialogue Notes (Teleprompter)\"\n")
		fmt.Fprintf(&b, "    PEAKCOL %d\n", RGBHexToReaperColor("#F59E0B"))
		b.WriteString("    VOLPAN 1 0 -1 -1 1\n")
		b.WriteString("    MUTESOLO 1 0 0\n")
		for _, cue := range sortedCues {
			posSec := float64(cue.StartMs) / 1000.0
			lenSec := float64(max(100, cue.EndMs-cue.StartMs)) / 1000.0
			b.WriteString("    <ITEM\n")
			fmt.Fprintf(&b, "      POSITION %.6f\n", posSec)
			fmt.Fprintf(&b, "      LENGTH %.6f\n", lenSec)
			fmt.Fprintf(&b, "      NAME %q\n", strings.ReplaceAll(cue.Character, `"`, `'`))
			if cue.ColorHex != "" {
				fmt.Fprintf(&b, "      COLOR %d\n", RGBHexToReaperColor(cue.ColorHex))
			}
			b.WriteString("      <NOTES\n")
			noteHeader := strings.TrimSpace(cue.Character)
			if cue.Actor != "" {
				noteHeader += " (" + cue.Actor + ")"
			}
			if noteHeader != "" {
				fmt.Fprintf(&b, "        |%s\n", strings.ReplaceAll(noteHeader, "\n", " "))
			}
			for _, line := range strings.Split(strings.ReplaceAll(cue.Text, "\r", ""), "\n") {
				fmt.Fprintf(&b, "        |%s\n", line)
			}
			b.WriteString("      >\n")
			b.WriteString("    >\n")
		}
		b.WriteString("  >\n")
	}

	// Actor / Voice stem tracks
	for _, tr := range proj.Tracks {
		mute := 0
		if tr.Muted {
			mute = 1
		}
		solo := 0
		if tr.Solo {
			solo = 1
		}
		vol := tr.Volume
		if vol <= 0 && !tr.Muted {
			vol = 1.0
		}
		b.WriteString("  <TRACK\n")
		fmt.Fprintf(&b, "    NAME %q\n", strings.ReplaceAll(tr.Name, `"`, `'`))
		if tr.ColorHex != "" {
			fmt.Fprintf(&b, "    PEAKCOL %d\n", RGBHexToReaperColor(tr.ColorHex))
		}
		fmt.Fprintf(&b, "    VOLPAN %.4f 0 -1 -1 1\n", vol)
		fmt.Fprintf(&b, "    MUTESOLO %d %d 0\n", mute, solo)
		for _, it := range tr.Items {
			if it.RelPath == "" {
				continue
			}
			posSec := float64(max(0, it.PositionMs)) / 1000.0
			lenSec := float64(max(100, it.LengthMs)) / 1000.0
			soffsSec := float64(max(0, it.OffsetMs)) / 1000.0
			itemVol := it.Volume
			if itemVol <= 0 {
				itemVol = 1.0
			}
			b.WriteString("    <ITEM\n")
			fmt.Fprintf(&b, "      POSITION %.6f\n", posSec)
			fmt.Fprintf(&b, "      LENGTH %.6f\n", lenSec)
			fmt.Fprintf(&b, "      SOFFS %.6f\n", soffsSec)
			fmt.Fprintf(&b, "      NAME %q\n", strings.ReplaceAll(it.Name, `"`, `'`))
			fmt.Fprintf(&b, "      VOLPAN %.4f 0 1 -1\n", itemVol)
			b.WriteString("      FADEIN 1 0.015 0 1 0 0 0\n")
			b.WriteString("      FADEOUT 1 0.015 0 1 0 0 0\n")
			if it.ColorHex != "" {
				fmt.Fprintf(&b, "      COLOR %d\n", RGBHexToReaperColor(it.ColorHex))
			}
			fmt.Fprintf(&b, "      <SOURCE %s\n", reaperSourceKind(it.RelPath))
			fmt.Fprintf(&b, "        FILE %q\n", it.RelPath)
			b.WriteString("      >\n")
			b.WriteString("    >\n")
		}
		b.WriteString("  >\n")
	}

	b.WriteString(">\n")
	return b.String(), nil
}

func reaperSourceKind(relPath string) string {
	lower := strings.ToLower(relPath)
	switch {
	case strings.HasSuffix(lower, ".flac"):
		return "FLAC"
	case strings.HasSuffix(lower, ".opus"), strings.HasSuffix(lower, ".ogg"):
		return "VORBIS"
	case strings.HasSuffix(lower, ".mp3"):
		return "MP3"
	default:
		return "WAVE"
	}
}

var ErrInvalidExportPath = errors.New("export: invalid relative path")
