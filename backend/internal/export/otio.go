package export

import (
	"encoding/json"
	"math"
)

type otioTimeline struct {
	Schema string        `json:"OTIO_SCHEMA"`
	Name   string        `json:"name"`
	Tracks otioStack     `json:"tracks"`
}

type otioStack struct {
	Schema   string      `json:"OTIO_SCHEMA"`
	Name     string      `json:"name"`
	Children []otioTrack `json:"children"`
}

type otioTrack struct {
	Schema   string     `json:"OTIO_SCHEMA"`
	Name     string     `json:"name"`
	Kind     string     `json:"kind"`
	Children []otioClip `json:"children"`
	Markers  []otioMarker `json:"markers,omitempty"`
}

type otioClip struct {
	Schema         string             `json:"OTIO_SCHEMA"`
	Name           string             `json:"name"`
	MediaReference otioExternalRef    `json:"media_reference"`
	SourceRange    otioTimeRange      `json:"source_range"`
	Metadata       map[string]any     `json:"metadata,omitempty"`
}

type otioExternalRef struct {
	Schema    string        `json:"OTIO_SCHEMA"`
	TargetURL string        `json:"target_url"`
	Available otioTimeRange `json:"available_range"`
}

type otioTimeRange struct {
	Schema    string           `json:"OTIO_SCHEMA"`
	StartTime otioRationalTime `json:"start_time"`
	Duration  otioRationalTime `json:"duration"`
}

type otioRationalTime struct {
	Schema string  `json:"OTIO_SCHEMA"`
	Value  float64 `json:"value"`
	Rate   float64 `json:"rate"`
}

type otioMarker struct {
	Schema      string        `json:"OTIO_SCHEMA"`
	Name        string        `json:"name"`
	Color       string        `json:"color"`
	MarkedRange otioTimeRange `json:"marked_range"`
}

// GenerateOTIO creates an OpenTimelineIO (.otio) JSON timeline compatible with DaVinci Resolve and Premiere.
func GenerateOTIO(proj ProjectExport) ([]byte, error) {
	if err := ValidateExportPaths(proj); err != nil {
		return nil, err
	}
	fpsNum := proj.FPSNum
	fpsDen := proj.FPSDen
	if fpsNum <= 0 || fpsDen <= 0 {
		fpsNum = 24000
		fpsDen = 1001
	}
	rate := float64(fpsNum) / float64(fpsDen)

	msToFrames := func(ms int64) float64 {
		return math.Round((float64(ms)/1000.0)*rate*1000) / 1000
	}
	makeRange := func(startMs, durMs int64) otioTimeRange {
		return otioTimeRange{
			Schema:    "TimeRange.1",
			StartTime: otioRationalTime{Schema: "RationalTime.1", Value: msToFrames(startMs), Rate: rate},
			Duration:  otioRationalTime{Schema: "RationalTime.1", Value: msToFrames(max(100, durMs)), Rate: rate},
		}
	}

	tracks := make([]otioTrack, 0, len(proj.Tracks)+2)

	if proj.VideoRelPath != "" {
		dur := max(proj.DurationMs, 1000)
		markers := make([]otioMarker, 0, len(proj.Cues))
		for _, c := range proj.Cues {
			markers = append(markers, otioMarker{
				Schema:      "Marker.2",
				Name:        c.Character + ": " + c.Text,
				Color:       "ORANGE",
				MarkedRange: makeRange(c.StartMs, max(100, c.EndMs-c.StartMs)),
			})
		}
		tracks = append(tracks, otioTrack{
			Schema:  "Track.1",
			Name:    "Video Reference",
			Kind:    "Video",
			Markers: markers,
			Children: []otioClip{{
				Schema: "Clip.2",
				Name:   "Video Reference",
				MediaReference: otioExternalRef{
					Schema:    "ExternalReference.1",
					TargetURL: proj.VideoRelPath,
					Available: makeRange(0, dur),
				},
				SourceRange: makeRange(0, dur),
			}},
		})
	}

	if proj.MERelPath != "" {
		dur := max(proj.DurationMs, 1000)
		tracks = append(tracks, otioTrack{
			Schema: "Track.1",
			Name:   "M&E / Original",
			Kind:   "Audio",
			Children: []otioClip{{
				Schema: "Clip.2",
				Name:   "M&E Instrumental",
				MediaReference: otioExternalRef{
					Schema:    "ExternalReference.1",
					TargetURL: proj.MERelPath,
					Available: makeRange(0, dur),
				},
				SourceRange: makeRange(0, dur),
			}},
		})
	}

	for _, tr := range proj.Tracks {
		clips := make([]otioClip, 0, len(tr.Items))
		for _, it := range tr.Items {
			if it.RelPath == "" {
				continue
			}
			clips = append(clips, otioClip{
				Schema: "Clip.2",
				Name:   it.Name,
				MediaReference: otioExternalRef{
					Schema:    "ExternalReference.1",
					TargetURL: it.RelPath,
					Available: makeRange(0, max(100, it.LengthMs)),
				},
				SourceRange: makeRange(it.OffsetMs, max(100, it.LengthMs)),
				Metadata: map[string]any{
					"dubdesk_position_ms": it.PositionMs,
					"dubdesk_volume":      it.Volume,
					"dubdesk_color":       it.ColorHex,
				},
			})
		}
		tracks = append(tracks, otioTrack{
			Schema:   "Track.1",
			Name:     tr.Name,
			Kind:     "Audio",
			Children: clips,
		})
	}

	tl := otioTimeline{
		Schema: "Timeline.1",
		Name:   proj.Title,
		Tracks: otioStack{
			Schema:   "Stack.1",
			Name:     "Tracks",
			Children: tracks,
		},
	}
	return json.MarshalIndent(tl, "", "  ")
}
