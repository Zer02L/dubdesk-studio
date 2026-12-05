package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/media"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
	"github.com/google/uuid"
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
	Project        ProjectDTO               `json:"project"`
	Episode        *EpisodeDTO              `json:"episode,omitempty"`
	MediaAssets    []MediaAssetDTO          `json:"media_assets"`
	Actors         []ActorDTO               `json:"actors"`
	Characters     []CharacterDTO           `json:"characters"`
	Cues           []CueDTO                 `json:"cues"`
	AudioTracks    []AudioTrackDTO          `json:"audio_tracks"`
	SubtitleStyles []SubtitleStyleRecordDTO `json:"subtitle_styles"`
	RenderJobs     []RenderJobDTO           `json:"render_jobs"`
	Fonts          []string                 `json:"fonts"`
}

func (s *Server) registerProjectRoutes() {
	type ListOut struct {
		Body struct {
			Projects []ProjectDTO `json:"projects"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "list-projects",
		Method:      http.MethodGet,
		Path:        "/api/projects",
		Summary:     "List all DubDesk Studio projects",
		Tags:        []string{"Projects"},
	}, func(ctx context.Context, _ *struct{}) (*ListOut, error) {
		rows, err := s.deps.DB.ReadQ.ListProjects(ctx)
		if err != nil {
			return nil, humaInternal(err)
		}
		var out ListOut
		out.Body.Projects = make([]ProjectDTO, 0, len(rows))
		for _, r := range rows {
			out.Body.Projects = append(out.Body.Projects, toProjectDTO(r))
		}
		return &out, nil
	})

	type CreateIn struct {
		Body struct {
			TitleRu    string `json:"title_ru" minLength:"1"`
			TitleEn    string `json:"title_en,omitempty"`
			FPSNum     int64  `json:"fps_num,omitempty"`
			FPSDen     int64  `json:"fps_den,omitempty"`
			DurationMs int64  `json:"duration_ms,omitempty"`
		}
	}
	type SnapshotOut struct {
		Body ProjectSnapshotDTO
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "create-project",
		Method:      http.MethodPost,
		Path:        "/api/projects",
		Summary:     "Create a new portable studio project",
		Tags:        []string{"Projects"},
	}, func(ctx context.Context, in *CreateIn) (*SnapshotOut, error) {
		id := "proj-" + uuid.NewString()[:8]
		shortID := id[len(id)-6:]
		titleForSlug := in.Body.TitleEn
		if titleForSlug == "" {
			titleForSlug = in.Body.TitleRu
		}
		folderName := store.SanitizeSlug(titleForSlug, shortID)
		fpsNum := in.Body.FPSNum
		fpsDen := in.Body.FPSDen
		if fpsNum <= 0 || fpsDen <= 0 {
			fpsNum, fpsDen = 24000, 1001
		}
		durMs := in.Body.DurationMs
		if durMs <= 0 {
			durMs = 75000
		}
		now := time.Now().UnixMilli()

		projDir, err := s.deps.ProjectFS.EnsureLayout(folderName)
		if err != nil {
			return nil, humaInternal(err)
		}

		err = s.deps.DB.ExecTx(ctx, func(q *sqlc.Queries) error {
			if _, err := q.CreateProject(ctx, sqlc.CreateProjectParams{
				ID:         id,
				Slug:       store.SanitizeSlug(titleForSlug, ""),
				FolderName: folderName,
				TitleRu:    in.Body.TitleRu,
				TitleEn:    in.Body.TitleEn,
				FpsNum:     fpsNum,
				FpsDen:     fpsDen,
				DurationMs: durMs,
				CreatedAt:  now,
				UpdatedAt:  now,
			}); err != nil {
				return err
			}
			if _, err := q.UpsertEpisode(ctx, sqlc.UpsertEpisodeParams{
				ID:        "ep-" + uuid.NewString()[:8],
				ProjectID: id,
				Season:    1,
				EpisodeNum: 1,
			}); err != nil {
				return err
			}
			return seedBuiltinStyles(ctx, q, id)
		})
		if err != nil {
			return nil, humaInternal(err)
		}

		_ = s.deps.ProjectFS.WriteManifest(folderName, store.ProjectManifest{
			ID:         id,
			Slug:       store.SanitizeSlug(titleForSlug, ""),
			FolderName: folderName,
			TitleRu:    in.Body.TitleRu,
			TitleEn:    in.Body.TitleEn,
			FPSNum:     fpsNum,
			FPSDen:     fpsDen,
			DurationMs: durMs,
			CreatedAt:  now,
			UpdatedAt:  now,
		})
		if s.deps.ReaperWatcher != nil {
			_ = s.deps.ReaperWatcher.WatchProject(id, folderName, filepath.Join(projDir, "reaper_watch"))
		}

		snap, err := s.loadProjectSnapshot(ctx, id)
		if err != nil {
			return nil, humaInternal(err)
		}
		return &SnapshotOut{Body: *snap}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "create-demo-project",
		Method:      http.MethodPost,
		Path:        "/api/projects/demo",
		Summary:     "Create or retrieve the pre-populated Cowboy Bebop studio demo project",
		Tags:        []string{"Projects"},
	}, func(ctx context.Context, _ *struct{}) (*SnapshotOut, error) {
		const demoID = "project-demo-bebop"
		if existing, err := s.deps.DB.ReadQ.GetProject(ctx, demoID); err == nil {
			_, _ = s.deps.ProjectFS.EnsureLayout(existing.FolderName)
			snap, err := s.loadProjectSnapshot(ctx, demoID)
			if err != nil {
				return nil, humaInternal(err)
			}
			return &SnapshotOut{Body: *snap}, nil
		}

		folderName := store.SanitizeSlug("Cowboy Bebop", "demo")
		projDir, err := s.deps.ProjectFS.EnsureLayout(folderName)
		if err != nil {
			return nil, humaInternal(err)
		}
		now := time.Now().UnixMilli()

		err = s.deps.DB.ExecTx(ctx, func(q *sqlc.Queries) error {
			if _, err := q.CreateProject(ctx, sqlc.CreateProjectParams{
				ID:         demoID,
				Slug:       "Cowboy_Bebop",
				FolderName: folderName,
				TitleRu:    "Ковбой Бибоп",
				TitleEn:    "Cowboy Bebop",
				FpsNum:     24000,
				FpsDen:     1001,
				DurationMs: 75000,
				CreatedAt:  now,
				UpdatedAt:  now,
			}); err != nil {
				return err
			}
			if _, err := q.UpsertEpisode(ctx, sqlc.UpsertEpisodeParams{
				ID:           "ep-demo-1",
				ProjectID:    demoID,
				MalID:        1,
				ImdbID:       "tt0213338",
				Season:       1,
				EpisodeNum:   1,
				EpisodeTitle: "Asteroid Blues",
			}); err != nil {
				return err
			}
			if err := seedDemoCastAndCues(ctx, q, demoID); err != nil {
				return err
			}
			return seedBuiltinStyles(ctx, q, demoID)
		})
		if err != nil {
			return nil, humaInternal(err)
		}

		_ = s.deps.ProjectFS.WriteManifest(folderName, store.ProjectManifest{
			ID:         demoID,
			Slug:       "Cowboy_Bebop",
			FolderName: folderName,
			TitleRu:    "Ковбой Бибоп",
			TitleEn:    "Cowboy Bebop",
			FPSNum:     24000,
			FPSDen:     1001,
			DurationMs: 75000,
			CreatedAt:  now,
			UpdatedAt:  now,
		})
		if s.deps.ReaperWatcher != nil {
			_ = s.deps.ReaperWatcher.WatchProject(demoID, folderName, filepath.Join(projDir, "reaper_watch"))
		}

		snap, err := s.loadProjectSnapshot(ctx, demoID)
		if err != nil {
			return nil, humaInternal(err)
		}
		return &SnapshotOut{Body: *snap}, nil
	})

	type ProjectIDIn struct {
		ID string `path:"id"`
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "get-project",
		Method:      http.MethodGet,
		Path:        "/api/projects/{id}",
		Summary:     "Get complete studio snapshot for a project",
		Tags:        []string{"Projects"},
	}, func(ctx context.Context, in *ProjectIDIn) (*SnapshotOut, error) {
		snap, err := s.loadProjectSnapshot(ctx, in.ID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, humaNotFound("project not found")
			}
			return nil, humaInternal(err)
		}
		return &SnapshotOut{Body: *snap}, nil
	})

	type UpdateProjectIn struct {
		ID   string `path:"id"`
		Body struct {
			TitleRu      *string `json:"title_ru,omitempty"`
			TitleEn      *string `json:"title_en,omitempty"`
			FPSNum       *int64  `json:"fps_num,omitempty"`
			FPSDen       *int64  `json:"fps_den,omitempty"`
			DurationMs   *int64  `json:"duration_ms,omitempty"`
			MALID        *int64  `json:"mal_id,omitempty"`
			IMDbID       *string `json:"imdb_id,omitempty"`
			AniLibriaID  *int64  `json:"anilibria_id,omitempty"`
			AniDBID      *int64  `json:"anidb_id,omitempty"`
			Season       *int64  `json:"season,omitempty"`
			EpisodeNum   *int64  `json:"episode_num,omitempty"`
			EpisodeTitle *string `json:"episode_title,omitempty"`
			PosterURL    *string `json:"poster_url,omitempty"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "update-project",
		Method:      http.MethodPatch,
		Path:        "/api/projects/{id}",
		Summary:     "Update project metadata or episode details",
		Tags:        []string{"Projects"},
	}, func(ctx context.Context, in *UpdateProjectIn) (*SnapshotOut, error) {
		proj, err := s.deps.DB.ReadQ.GetProject(ctx, in.ID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, humaNotFound("project not found")
			}
			return nil, humaInternal(err)
		}
		if in.Body.TitleRu != nil {
			proj.TitleRu = *in.Body.TitleRu
		}
		if in.Body.TitleEn != nil {
			proj.TitleEn = *in.Body.TitleEn
		}
		if in.Body.FPSNum != nil && *in.Body.FPSNum > 0 {
			proj.FpsNum = *in.Body.FPSNum
		}
		if in.Body.FPSDen != nil && *in.Body.FPSDen > 0 {
			proj.FpsDen = *in.Body.FPSDen
		}
		if in.Body.DurationMs != nil && *in.Body.DurationMs > 0 {
			proj.DurationMs = *in.Body.DurationMs
		}
		now := time.Now().UnixMilli()

		updatedProj, err := s.deps.DB.WriteQ.UpdateProject(ctx, sqlc.UpdateProjectParams{
			TitleRu:    proj.TitleRu,
			TitleEn:    proj.TitleEn,
			FpsNum:     proj.FpsNum,
			FpsDen:     proj.FpsDen,
			DurationMs: proj.DurationMs,
			UpdatedAt:  now,
			ID:         proj.ID,
		})
		if err != nil {
			return nil, humaInternal(err)
		}

		ep, epErr := s.deps.DB.ReadQ.GetEpisodeByProject(ctx, proj.ID)
		if errors.Is(epErr, sql.ErrNoRows) {
			ep = sqlc.Episode{ID: "ep-" + uuid.NewString()[:8], ProjectID: proj.ID, Season: 1, EpisodeNum: 1}
		}
		if in.Body.MALID != nil {
			ep.MalID = *in.Body.MALID
		}
		if in.Body.IMDbID != nil {
			ep.ImdbID = *in.Body.IMDbID
		}
		if in.Body.AniLibriaID != nil {
			ep.AnilibriaID = *in.Body.AniLibriaID
		}
		if in.Body.AniDBID != nil {
			ep.AnidbID = *in.Body.AniDBID
		}
		if in.Body.Season != nil {
			ep.Season = *in.Body.Season
		}
		if in.Body.EpisodeNum != nil {
			ep.EpisodeNum = *in.Body.EpisodeNum
		}
		if in.Body.EpisodeTitle != nil {
			ep.EpisodeTitle = *in.Body.EpisodeTitle
		}
		if in.Body.PosterURL != nil {
			ep.PosterUrl = *in.Body.PosterURL
		}
		_, _ = s.deps.DB.WriteQ.UpsertEpisode(ctx, sqlc.UpsertEpisodeParams{
			ID:           ep.ID,
			ProjectID:    proj.ID,
			MalID:        ep.MalID,
			ImdbID:       ep.ImdbID,
			AnilibriaID:  ep.AnilibriaID,
			AnidbID:      ep.AnidbID,
			Season:       ep.Season,
			EpisodeNum:   ep.EpisodeNum,
			EpisodeTitle: ep.EpisodeTitle,
			PosterUrl:    ep.PosterUrl,
		})

		_ = s.deps.ProjectFS.WriteManifest(updatedProj.FolderName, store.ProjectManifest{
			ID:         updatedProj.ID,
			Slug:       updatedProj.Slug,
			FolderName: updatedProj.FolderName,
			TitleRu:    updatedProj.TitleRu,
			TitleEn:    updatedProj.TitleEn,
			FPSNum:     updatedProj.FpsNum,
			FPSDen:     updatedProj.FpsDen,
			DurationMs: updatedProj.DurationMs,
			CreatedAt:  updatedProj.CreatedAt,
			UpdatedAt:  updatedProj.UpdatedAt,
		})

		snap, err := s.loadProjectSnapshot(ctx, proj.ID)
		if err != nil {
			return nil, humaInternal(err)
		}
		return &SnapshotOut{Body: *snap}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "delete-project",
		Method:      http.MethodDelete,
		Path:        "/api/projects/{id}",
		Summary:     "Delete a project from the database",
		Tags:        []string{"Projects"},
	}, func(ctx context.Context, in *ProjectIDIn) (*struct{}, error) {
		if err := s.deps.DB.WriteQ.DeleteProject(ctx, in.ID); err != nil {
			return nil, humaInternal(err)
		}
		return nil, nil
	})
}

func (s *Server) loadProjectSnapshot(ctx context.Context, projectID string) (*ProjectSnapshotDTO, error) {
	proj, err := s.deps.DB.ReadQ.GetProject(ctx, projectID)
	if err != nil {
		return nil, err
	}

	var epDTO *EpisodeDTO
	if ep, err := s.deps.DB.ReadQ.GetEpisodeByProject(ctx, projectID); err == nil {
		epDTO = &EpisodeDTO{
			ID:           ep.ID,
			ProjectID:    ep.ProjectID,
			MALID:        ep.MalID,
			IMDbID:       ep.ImdbID,
			AniLibriaID:  ep.AnilibriaID,
			AniDBID:      ep.AnidbID,
			Season:       ep.Season,
			EpisodeNum:   ep.EpisodeNum,
			EpisodeTitle: ep.EpisodeTitle,
			PosterURL:    ep.PosterUrl,
		}
	}

	mediaRows, _ := s.deps.DB.ReadQ.ListMediaAssetsByProject(ctx, projectID)
	actorRows, _ := s.deps.DB.ReadQ.ListActorsByProject(ctx, projectID)
	charRows, _ := s.deps.DB.ReadQ.ListCharactersByProject(ctx, projectID)
	cueRows, _ := s.deps.DB.ReadQ.ListCuesByProject(ctx, projectID)
	takeRows, _ := s.deps.DB.ReadQ.ListTakesByProject(ctx, projectID)
	trackRows, _ := s.deps.DB.ReadQ.ListAudioTracksByProject(ctx, projectID)
	styleRows, _ := s.deps.DB.ReadQ.ListSubtitleStylesByProject(ctx, projectID)
	jobRows, _ := s.deps.DB.ReadQ.ListRenderJobsByProject(ctx, projectID)

	takesByCue := make(map[string][]CueTakeDTO)
	for _, tk := range takeRows {
		takesByCue[tk.CueID] = append(takesByCue[tk.CueID], toCueTakeDTO(tk))
	}

	mediaAssets := make([]MediaAssetDTO, 0, len(mediaRows))
	for _, m := range mediaRows {
		mediaAssets = append(mediaAssets, MediaAssetDTO{
			ID:              m.ID,
			ProjectID:       m.ProjectID,
			Kind:            m.Kind,
			RelPath:         m.RelPath,
			CodecInfoJSON:   m.CodecInfoJson,
			AudioTrackIndex: m.AudioTrackIndex,
			DurationMs:      m.DurationMs,
			SampleRate:      m.SampleRate,
			CreatedAt:       m.CreatedAt,
		})
	}

	actors := make([]ActorDTO, 0, len(actorRows))
	for _, a := range actorRows {
		actors = append(actors, toActorDTO(a))
	}

	chars := make([]CharacterDTO, 0, len(charRows))
	for _, c := range charRows {
		chars = append(chars, toCharacterDTO(c))
	}

	cues := make([]CueDTO, 0, len(cueRows))
	for _, q := range cueRows {
		tks := takesByCue[q.ID]
		if tks == nil {
			tks = []CueTakeDTO{}
		}
		cues = append(cues, toCueDTO(q, tks))
	}

	tracks := make([]AudioTrackDTO, 0, len(trackRows))
	for _, tr := range trackRows {
		tracks = append(tracks, toAudioTrackDTO(tr))
	}

	styles := make([]SubtitleStyleRecordDTO, 0, len(styleRows))
	for _, st := range styleRows {
		var parsed subtitles.SubtitleStyle
		_ = json.Unmarshal([]byte(st.StyleJson), &parsed)
		styles = append(styles, SubtitleStyleRecordDTO{
			ID:        st.ID,
			ProjectID: st.ProjectID,
			Name:      st.Name,
			IsActive:  st.IsActive == 1,
			IsBuiltin: st.IsBuiltin == 1,
			Style:     parsed,
		})
	}

	jobs := make([]RenderJobDTO, 0, len(jobRows))
	for _, j := range jobRows {
		jobs = append(jobs, RenderJobDTO{
			ID:            j.ID,
			ProjectID:     j.ProjectID,
			Kind:          j.Kind,
			Status:        j.Status,
			Progress:      j.Progress,
			OutputRelPath: j.OutputRelPath,
			ErrorText:     j.ErrorText,
			CreatedAt:     j.CreatedAt,
			UpdatedAt:     j.UpdatedAt,
		})
	}

	var fonts []string
	if fontsDir, err := s.deps.ProjectFS.Resolve(proj.FolderName, "subtitles/fonts"); err == nil {
		fonts, _ = media.ListFonts(fontsDir)
	}
	if fonts == nil {
		fonts = []string{}
	}

	return &ProjectSnapshotDTO{
		Project:        toProjectDTO(proj),
		Episode:        epDTO,
		MediaAssets:    mediaAssets,
		Actors:         actors,
		Characters:     chars,
		Cues:           cues,
		AudioTracks:    tracks,
		SubtitleStyles: styles,
		RenderJobs:     jobs,
		Fonts:          fonts,
	}, nil
}

func seedBuiltinStyles(ctx context.Context, q *sqlc.Queries, projectID string) error {
	for i, preset := range subtitles.BuiltinPresets() {
		raw, err := json.Marshal(preset.Style)
		if err != nil {
			return err
		}
		isActive := int64(0)
		if i == 0 {
			isActive = 1
		}
		if _, err := q.CreateSubtitleStyle(ctx, sqlc.CreateSubtitleStyleParams{
			ID:        projectID + "-" + preset.ID,
			ProjectID: projectID,
			Name:      preset.Name,
			IsActive:  isActive,
			IsBuiltin: 1,
			StyleJson: string(raw),
		}); err != nil {
			return err
		}
	}
	return nil
}

func seedDemoCastAndCues(ctx context.Context, q *sqlc.Queries, projectID string) error {
	actors := []sqlc.CreateActorParams{
		{ID: projectID + "-actor-1", ProjectID: projectID, Name: "Алексей В.", VoiceType: "Баритон · главные роли", Gender: "male", ColorHex: "#3B82F6"},
		{ID: projectID + "-actor-2", ProjectID: projectID, Name: "Мария К.", VoiceType: "Меццо-сопрано · женские роли", Gender: "female", ColorHex: "#EC4899"},
		{ID: projectID + "-actor-3", ProjectID: projectID, Name: "Дмитрий Р.", VoiceType: "Характерный · вторые планы", Gender: "male", ColorHex: "#F59E0B"},
	}
	for _, a := range actors {
		if _, err := q.CreateActor(ctx, a); err != nil {
			return err
		}
	}

	chars := []sqlc.CreateCharacterParams{
		{ID: projectID + "-char-1", ProjectID: projectID, Name: "Spike Spiegel", Role: "Main", Gender: "male", ActorID: sql.NullString{String: actors[0].ID, Valid: true}, ColorHex: "#3B82F6", Note: "Спокойный, ироничный тон", AliasesJson: "[]"},
		{ID: projectID + "-char-2", ProjectID: projectID, Name: "Jet Black", Role: "Main", Gender: "male", ActorID: sql.NullString{String: actors[2].ID, Valid: true}, ColorHex: "#F59E0B", Note: "Низкий хрипловатый голос", AliasesJson: "[]"},
		{ID: projectID + "-char-3", ProjectID: projectID, Name: "Faye Valentine", Role: "Main", Gender: "female", ActorID: sql.NullString{String: actors[1].ID, Valid: true}, ColorHex: "#EC4899", Note: "Дерзкая, быстрая подача", AliasesJson: "[]"},
		{ID: projectID + "-char-4", ProjectID: projectID, Name: "Asimov Solensan", Role: "Supporting", Gender: "male", ActorID: sql.NullString{String: actors[0].ID, Valid: true}, ColorHex: "#F97316", Note: "Напряжённый, на взводе", AliasesJson: "[]"},
		{ID: projectID + "-char-5", ProjectID: projectID, Name: "Katerina Solensan", Role: "Supporting", Gender: "female", ActorID: sql.NullString{String: actors[1].ID, Valid: true}, ColorHex: "#14B8A6", Note: "Тихий, тревожный голос", AliasesJson: "[]"},
		{ID: projectID + "-char-6", ProjectID: projectID, Name: "Диктор эфира", Role: "Supporting", Gender: "neutral", ColorHex: "#8B5CF6", Note: "Радио-фильтр, дикторская подача", AliasesJson: "[]"},
	}
	for _, c := range chars {
		if _, err := q.CreateCharacter(ctx, c); err != nil {
			return err
		}
	}

	demoCues := []struct {
		charIdx int
		startMs int64
		endMs   int64
		text    string
		sec     string
	}{
		{5, 2000, 6400, "Добро пожаловать в эфир «Большого Выстрела» — шоу для охотников за головами!", "Welcome to Big Shot, the show for bounty hunters across the solar system!"},
		{1, 7100, 11200, "Опять перец с говядиной, только без говядины. Денег на счёте ноль.", "Bell peppers and beef again, except there is no beef. We are broke."},
		{0, 11500, 15600, "Тогда не называй это перцем с говядиной, Джет. Просто скажи «перец».", "Then do not call it bell peppers and beef, Jet. Just call it peppers."},
		{1, 16000, 20800, "Тихо. Цель на Тихуане — Асимов Соленсан. За него дают два с половиной миллиона.", "Quiet. Target on Tijuana — Asimov Solensan. Bounty is two and a half million."},
		{0, 21400, 24900, "Два с половиной? Ладно, ради такого я даже поднимусь с дивана.", "Two and a half? Alright, for that I might actually get off the couch."},
		{3, 25100, 29500, "Катерина, корабль ждёт на седьмом доке. Не оглядывайся, просто иди за мной!", "Katerina, the ship is waiting at Dock 7. Do not look back, just follow me!"},
		{4, 29800, 34000, "Асимов, они уже перекрыли терминал... Мы не успеем до старта.", "Asimov, they already locked down the terminal... We will not make it in time."},
		{2, 35200, 39800, "Какие драматичные проводы! Жаль портить вечер, но награда моя.", "Such a dramatic farewell! Hate to ruin the evening, but that bounty is mine."},
		{0, 40300, 44500, "Эй, очередь занимать не учили? Мы нашли его на двадцать минут раньше.", "Hey, did nobody teach you to wait in line? We found him twenty minutes ago."},
		{3, 44200, 48000, "Никто из вас не получит ни вулонга! Убирайтесь с дороги!", "None of you are getting a single woolong! Get out of my way!"},
		{1, 49000, 53600, "Спайк, он пошёл к орбитальным вратам! Запускаю перехватчик по третьему вектору.", "Spike, he is heading for the orbital gate! Launching intercept along vector three."},
		{4, 54500, 58800, "Пожалуйста, остановись... Это уже не та жизнь, о которой мы мечтали на Марсе.", "Please stop... This is not the life we dreamed of back on Mars."},
		{2, 59100, 63400, "Слишком поздно для разговоров. Джет, прикрой левый фланг!", "Too late for speeches. Jet, cover the left flank!"},
		{0, 64500, 69200, "Как вода, приятель... Нужно просто двигаться в такт и не ловить пули лицом.", "Be like water, pal... Just move with the rhythm and do not catch bullets."},
	}
	for i, c := range demoCues {
		if _, err := q.CreateCue(ctx, sqlc.CreateCueParams{
			ID:            projectID + "-cue-" + string(rune('a'+i)),
			ProjectID:     projectID,
			CharacterID:   sql.NullString{String: chars[c.charIdx].ID, Valid: true},
			StartMs:       c.startMs,
			EndMs:         c.endMs,
			Text:          c.text,
			SecondaryText: c.sec,
			Status:        "pending",
			SortOrder:     int64(i),
		}); err != nil {
			return err
		}
	}
	return nil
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
