package subtitles

import "strings"

// Cue represents a single parsed or exported subtitle cue in integer milliseconds.
type Cue struct {
	StartMs       int64  `json:"start_ms"`
	EndMs         int64  `json:"end_ms"`
	Text          string `json:"text"`
	SecondaryText string `json:"secondary_text,omitempty"`
	Speaker       string `json:"speaker,omitempty"`
	StyleName     string `json:"style_name,omitempty"`
	Status        string `json:"status,omitempty"`
	ReviewNote    string `json:"review_note,omitempty"`
	ActorName     string `json:"actor_name,omitempty"`
	RawASS        string `json:"raw_ass,omitempty"`
}

// SubtitleStyle mirrors the frontend ASS/teleprompter style specification.
type SubtitleStyle struct {
	FontFamily            string  `json:"fontFamily"`
	FontSize              int     `json:"fontSize"`
	FontWeight            int     `json:"fontWeight"`
	LetterSpacing         float64 `json:"letterSpacing"`
	LineHeight            float64 `json:"lineHeight"`
	TextColor             string  `json:"textColor"`
	TextColorFromActor    *bool   `json:"textColorFromActor,omitempty"`
	TextAlign             string  `json:"textAlign"`
	BottomOffset          float64 `json:"bottomOffset"`
	MaxWidthPercent       float64 `json:"maxWidthPercent"`
	ShowSpeakerName       bool    `json:"showSpeakerName"`
	SpeakerColorFromTrack bool    `json:"speakerColorFromTrack"`
	ShowSecondaryLang     bool    `json:"showSecondaryLang"`
	OutlineEnabled        bool    `json:"outlineEnabled"`
	OutlineWidth          float64 `json:"outlineWidth"`
	OutlineColor          string  `json:"outlineColor"`
	ShadowEnabled         bool    `json:"shadowEnabled"`
	ShadowColor           string  `json:"shadowColor"`
	ShadowColorFromActor  *bool   `json:"shadowColorFromActor,omitempty"`
	ShadowOpacity         float64 `json:"shadowOpacity"`
	ShadowOffsetX         float64 `json:"shadowOffsetX"`
	ShadowOffsetY         float64 `json:"shadowOffsetY"`
	ShadowBlur            float64 `json:"shadowBlur"`
	BgMode                string  `json:"bgMode"`
	BgColor               string  `json:"bgColor"`
	BgOpacity             float64 `json:"bgOpacity"`
	BgPaddingX            float64 `json:"bgPaddingX"`
	BgPaddingY            float64 `json:"bgPaddingY"`
	BgRadius              float64 `json:"bgRadius"`
	BgBlur                float64 `json:"bgBlur"`
	MatchOriginalVideo    *bool   `json:"matchOriginalVideo,omitempty"`
}

// SubtitleSourceMetrics captures original ASS layout metrics normalized to a 1080p frame.
type SubtitleSourceMetrics struct {
	PlayResY     int     `json:"play_res_y"`
	FontSize     int     `json:"font_size"`
	MarginV      int     `json:"margin_v"`
	BottomOffset float64 `json:"bottom_offset"`
	DubDeskSize  int     `json:"dubdesk_size"`
	LineHeight   float64 `json:"line_height"`
}

// SubtitlePreset represents a named built-in or user subtitle preset.
type SubtitlePreset struct {
	ID      string        `json:"id"`
	Name    string        `json:"name"`
	BuiltIn bool          `json:"builtIn"`
	Style   SubtitleStyle `json:"style"`
}

func boolPtr(v bool) *bool { return &v }

// BuiltinPresets returns the five standard DubDesk Studio subtitle presets (index 0 is the active default).
func BuiltinPresets() []SubtitlePreset {
	return []SubtitlePreset{
		{
			ID:      "preset-default",
			Name:    "По умолчанию",
			BuiltIn: true,
			Style: SubtitleStyle{
				FontFamily:            "Montserrat",
				FontSize:              31,
				FontWeight:            700,
				LetterSpacing:         0.3,
				LineHeight:            1.35,
				TextColor:             "#deddda",
				TextColorFromActor:    boolPtr(true),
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
				ShadowColorFromActor:  boolPtr(false),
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
			},
		},
		{
			ID:      "preset-anime",
			Name:    "Аниме-фансаб",
			BuiltIn: true,
			Style: SubtitleStyle{
				FontFamily:            "'Montserrat', sans-serif",
				FontSize:              28,
				FontWeight:            700,
				LetterSpacing:         0.2,
				LineHeight:            1.28,
				TextColor:             "#FFFFFF",
				TextColorFromActor:    boolPtr(true),
				TextAlign:             "center",
				BottomOffset:          8,
				MaxWidthPercent:       82,
				ShowSpeakerName:       true,
				SpeakerColorFromTrack: true,
				ShowSecondaryLang:     false,
				OutlineEnabled:        true,
				OutlineWidth:          2.5,
				OutlineColor:          "#0A0C10",
				ShadowEnabled:         true,
				ShadowColor:           "#000000",
				ShadowColorFromActor:  boolPtr(false),
				ShadowOpacity:         0.9,
				ShadowOffsetX:         0,
				ShadowOffsetY:         3,
				ShadowBlur:            6,
				BgMode:                "none",
				BgColor:               "#0B0D12",
				BgOpacity:             0.65,
				BgPaddingX:            14,
				BgPaddingY:            6,
				BgRadius:              6,
				BgBlur:                0,
			},
		},
		{
			ID:      "preset-cinema",
			Name:    "Кинотеатр",
			BuiltIn: true,
			Style: SubtitleStyle{
				FontFamily:            "Montserrat",
				FontSize:              26,
				FontWeight:            700,
				LetterSpacing:         0.3,
				LineHeight:            1.22,
				TextColor:             "#deddda",
				TextColorFromActor:    boolPtr(true),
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
				ShadowColorFromActor:  boolPtr(false),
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
				MatchOriginalVideo:    boolPtr(true),
			},
		},
		{
			ID:      "preset-streaming",
			Name:    "Стриминг (подложка)",
			BuiltIn: true,
			Style: SubtitleStyle{
				FontFamily:            "'Rubik', sans-serif",
				FontSize:              24,
				FontWeight:            500,
				LetterSpacing:         0.1,
				LineHeight:            1.38,
				TextColor:             "#F8FAFC",
				TextColorFromActor:    boolPtr(true),
				TextAlign:             "center",
				BottomOffset:          7,
				MaxWidthPercent:       80,
				ShowSpeakerName:       true,
				SpeakerColorFromTrack: true,
				ShowSecondaryLang:     false,
				OutlineEnabled:        false,
				OutlineWidth:          0,
				OutlineColor:          "#000000",
				ShadowEnabled:         true,
				ShadowColor:           "#000000",
				ShadowColorFromActor:  boolPtr(false),
				ShadowOpacity:         0.5,
				ShadowOffsetX:         0,
				ShadowOffsetY:         1,
				ShadowBlur:            3,
				BgMode:                "per-line",
				BgColor:               "#090B0E",
				BgOpacity:             0.78,
				BgPaddingX:            12,
				BgPaddingY:            4,
				BgRadius:              4,
				BgBlur:                4,
			},
		},
		{
			ID:      "preset-teleprompter",
			Name:    "Суфлёр актёра",
			BuiltIn: true,
			Style: SubtitleStyle{
				FontFamily:            "'Plus Jakarta Sans', sans-serif",
				FontSize:              32,
				FontWeight:            700,
				LetterSpacing:         0.3,
				LineHeight:            1.32,
				TextColor:             "#FFFFFF",
				TextColorFromActor:    boolPtr(true),
				TextAlign:             "center",
				BottomOffset:          10,
				MaxWidthPercent:       88,
				ShowSpeakerName:       true,
				SpeakerColorFromTrack: true,
				ShowSecondaryLang:     true,
				OutlineEnabled:        false,
				OutlineWidth:          0,
				OutlineColor:          "#000000",
				ShadowEnabled:         false,
				ShadowColor:           "#000000",
				ShadowColorFromActor:  boolPtr(false),
				ShadowOpacity:         0.4,
				ShadowOffsetX:         0,
				ShadowOffsetY:         2,
				ShadowBlur:            4,
				BgMode:                "box",
				BgColor:               "#0D0F13",
				BgOpacity:             0.86,
				BgPaddingX:            20,
				BgPaddingY:            10,
				BgRadius:              8,
				BgBlur:                8,
			},
		},
	}
}

// ResolveAssFontName maps a CSS fontFamily string to a clean ASS font name.
func ResolveAssFontName(cssFamily string) string {
	switch {
	case strings.Contains(cssFamily, "Plus Jakarta Sans"):
		return "Plus Jakarta Sans"
	case strings.Contains(cssFamily, "Montserrat"):
		return "Montserrat"
	case strings.Contains(cssFamily, "Rubik"):
		return "Rubik"
	case strings.Contains(cssFamily, "Oswald"):
		return "Oswald"
	case strings.Contains(cssFamily, "PT Serif"):
		return "PT Serif"
	case strings.Contains(cssFamily, "JetBrains Mono"):
		return "JetBrains Mono"
	default:
		return "Manrope"
	}
}
