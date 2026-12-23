package api

import (
	"encoding/json"

	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
)

type ProjectDTO struct {
	ID         string `json:"id"`
	Slug       string `json:"slug"`
	FolderName string `json:"folder_name"`
	TitleRu    string `json:"title_ru"`
	TitleEn    string `json:"title_en"`
	FPSNum     int64  `json:"fps_num"`
	FPSDen     int64  `json:"fps_den"`
	DurationMs int64  `json:"duration_ms"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
}

type EpisodeDTO struct {
	ID           string `json:"id"`
	ProjectID    string `json:"project_id"`
	MALID        int64  `json:"mal_id"`
	IMDbID       string `json:"imdb_id"`
	AniLibriaID  int64  `json:"anilibria_id"`
	AniDBID      int64  `json:"anidb_id"`
	Season       int64  `json:"season"`
	EpisodeNum   int64  `json:"episode_num"`
	EpisodeTitle string `json:"episode_title"`
	PosterURL    string `json:"poster_url"`
	MediaType    string `json:"media_type,omitempty"`
}

type MediaAssetDTO struct {
	ID              string `json:"id"`
	ProjectID       string `json:"project_id"`
	Kind            string `json:"kind"`
	RelPath         string `json:"rel_path"`
	CodecInfoJSON   string `json:"codec_info_json"`
	AudioTrackIndex int64  `json:"audio_track_index"`
	DurationMs      int64  `json:"duration_ms"`
	SampleRate      int64  `json:"sample_rate"`
	CreatedAt       int64  `json:"created_at"`
}

type ActorDTO struct {
	ID              string `json:"id"`
	ProjectID       string `json:"project_id"`
	Name            string `json:"name"`
	VoiceType       string `json:"voice_type"`
	Gender          string `json:"gender,omitempty"`
	ColorHex        string `json:"color_hex"`
	DeviceLatencyMs int64  `json:"device_latency_ms"`
	DiscordUserID   string `json:"discord_user_id"`
}

type CharacterDTO struct {
	ID        string   `json:"id"`
	ProjectID string   `json:"project_id"`
	Name      string   `json:"name"`
	Role      string   `json:"role"`
	Gender    string   `json:"gender,omitempty"`
	ActorID   string   `json:"actor_id,omitempty"`
	ColorHex  string   `json:"color_hex"`
	Muted     bool     `json:"muted"`
	Solo      bool     `json:"solo"`
	Note      string   `json:"note"`
	AvatarURL string   `json:"avatar_url,omitempty"`
	Aliases   []string `json:"aliases,omitempty"`
}

type CueTakeDTO struct {
	ID            string `json:"id"`
	CueID         string `json:"cue_id"`
	ActorID       string `json:"actor_id,omitempty"`
	SessionID     string `json:"session_id"`
	WAVRelPath    string `json:"wav_rel_path"`
	OpusRelPath   string `json:"opus_rel_path"`
	PeaksRelPath  string `json:"peaks_rel_path"`
	StartOffsetMs int64  `json:"start_offset_ms"`
	DurationMs    int64  `json:"duration_ms"`
	CreatedAt     int64  `json:"created_at"`
}

type CueDTO struct {
	ID            string       `json:"id"`
	ProjectID     string       `json:"project_id"`
	CharacterID   string       `json:"character_id,omitempty"`
	StartMs       int64        `json:"start_ms"`
	EndMs         int64        `json:"end_ms"`
	Text          string       `json:"text"`
	SecondaryText string       `json:"secondary_text"`
	Status        string       `json:"status"`
	ActiveTakeID  string       `json:"active_take_id"`
	ReviewNote    string       `json:"review_note"`
	SortOrder     int64        `json:"sort_order"`
	Takes         []CueTakeDTO `json:"takes"`
}

type AudioTrackDTO struct {
	ID           string  `json:"id"`
	ProjectID    string  `json:"project_id"`
	ActorID      string  `json:"actor_id,omitempty"`
	Source       string  `json:"source"`
	Name         string  `json:"name"`
	WAVRelPath   string  `json:"wav_rel_path"`
	OpusRelPath  string  `json:"opus_rel_path"`
	PeaksRelPath string  `json:"peaks_rel_path"`
	StartMs      int64   `json:"start_ms"`
	OffsetMs     int64   `json:"offset_ms"`
	Volume       float64 `json:"volume"`
	Muted        bool    `json:"muted"`
	Solo         bool    `json:"solo"`
	ColorHex     string  `json:"color_hex"`
	DurationMs   int64   `json:"duration_ms"`
	CreatedAt    int64   `json:"created_at"`
}

type SubtitleStyleRecordDTO struct {
	ID        string                  `json:"id"`
	ProjectID string                  `json:"project_id"`
	Name      string                  `json:"name"`
	IsActive  bool                    `json:"is_active"`
	IsBuiltin bool                    `json:"is_builtin"`
	Style     subtitles.SubtitleStyle `json:"style"`
}

type RenderJobDTO struct {
	ID            string  `json:"id"`
	ProjectID     string  `json:"project_id"`
	Kind          string  `json:"kind"`
	Status        string  `json:"status"`
	Progress      float64 `json:"progress"`
	OutputRelPath string  `json:"output_rel_path"`
	ErrorText     string  `json:"error_text"`
	CreatedAt     int64   `json:"created_at"`
	UpdatedAt     int64   `json:"updated_at"`
}

type ProjectSnapshotDTO struct {
	Project                ProjectDTO                       `json:"project"`
	Episode                *EpisodeDTO                      `json:"episode,omitempty"`
	MediaAssets            []MediaAssetDTO                  `json:"media_assets"`
	Actors                 []ActorDTO                       `json:"actors"`
	Characters             []CharacterDTO                   `json:"characters"`
	Cues                   []CueDTO                         `json:"cues"`
	AudioTracks            []AudioTrackDTO                  `json:"audio_tracks"`
	SubtitleStyles         []SubtitleStyleRecordDTO         `json:"subtitle_styles"`
	RenderJobs             []RenderJobDTO                   `json:"render_jobs"`
	Fonts                  []string                         `json:"fonts"`
	SubtitlesUnattributed  bool                             `json:"subtitles_unattributed,omitempty"`
	SubtitlesLegacyGuessed bool                             `json:"subtitles_legacy_guessed,omitempty"`
	SubtitleSourceMetrics  *subtitles.SubtitleSourceMetrics `json:"subtitle_source_metrics,omitempty"`
}

func toProjectDTO(p sqlc.Project) ProjectDTO {
	return ProjectDTO{
		ID:         p.ID,
		Slug:       p.Slug,
		FolderName: p.FolderName,
		TitleRu:    p.TitleRu,
		TitleEn:    p.TitleEn,
		FPSNum:     p.FpsNum,
		FPSDen:     p.FpsDen,
		DurationMs: p.DurationMs,
		CreatedAt:  p.CreatedAt,
		UpdatedAt:  p.UpdatedAt,
	}
}

func toActorDTO(a sqlc.Actor) ActorDTO {
	return ActorDTO{
		ID:              a.ID,
		ProjectID:       a.ProjectID,
		Name:            a.Name,
		VoiceType:       a.VoiceType,
		Gender:          a.Gender,
		ColorHex:        a.ColorHex,
		DeviceLatencyMs: a.DeviceLatencyMs,
		DiscordUserID:   a.DiscordUserID,
	}
}

func toCharacterDTO(c sqlc.Character) CharacterDTO {
	var aliases []string
	if c.AliasesJson != "" && c.AliasesJson != "[]" {
		_ = json.Unmarshal([]byte(c.AliasesJson), &aliases)
	}
	return CharacterDTO{
		ID:        c.ID,
		ProjectID: c.ProjectID,
		Name:      c.Name,
		Role:      c.Role,
		Gender:    c.Gender,
		ActorID:   c.ActorID.String,
		ColorHex:  c.ColorHex,
		Muted:     c.Muted == 1,
		Solo:      c.Solo == 1,
		Note:      c.Note,
		AvatarURL: c.AvatarUrl,
		Aliases:   aliases,
	}
}

func toCueTakeDTO(tk sqlc.CueTake) CueTakeDTO {
	return CueTakeDTO{
		ID:            tk.ID,
		CueID:         tk.CueID,
		ActorID:       tk.ActorID.String,
		SessionID:     tk.SessionID,
		WAVRelPath:    tk.WavRelPath,
		OpusRelPath:   tk.OpusRelPath,
		PeaksRelPath:  tk.PeaksRelPath,
		StartOffsetMs: tk.StartOffsetMs,
		DurationMs:    tk.DurationMs,
		CreatedAt:     tk.CreatedAt,
	}
}

func toCueDTO(q sqlc.Cue, takes []CueTakeDTO) CueDTO {
	return CueDTO{
		ID:            q.ID,
		ProjectID:     q.ProjectID,
		CharacterID:   q.CharacterID.String,
		StartMs:       q.StartMs,
		EndMs:         q.EndMs,
		Text:          q.Text,
		SecondaryText: q.SecondaryText,
		Status:        q.Status,
		ActiveTakeID:  q.ActiveTakeID,
		ReviewNote:    q.ReviewNote,
		SortOrder:     q.SortOrder,
		Takes:         takes,
	}
}

func toAudioTrackDTO(tr sqlc.AudioTrack) AudioTrackDTO {
	return AudioTrackDTO{
		ID:           tr.ID,
		ProjectID:    tr.ProjectID,
		ActorID:      tr.ActorID.String,
		Source:       tr.Source,
		Name:         tr.Name,
		WAVRelPath:   tr.WavRelPath,
		OpusRelPath:  tr.OpusRelPath,
		PeaksRelPath: tr.PeaksRelPath,
		StartMs:      tr.StartMs,
		OffsetMs:     tr.OffsetMs,
		Volume:       tr.Volume,
		Muted:        tr.Muted == 1,
		Solo:         tr.Solo == 1,
		ColorHex:     tr.ColorHex,
		DurationMs:   tr.DurationMs,
		CreatedAt:    tr.CreatedAt,
	}
}
