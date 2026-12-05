package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"path/filepath"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/google/uuid"
)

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
				ID:         "ep-" + uuid.NewString()[:8],
				ProjectID:  id,
				Season:     1,
				EpisodeNum: 1,
				MediaType:  "anime",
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
				MediaType:    "anime",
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
			MediaType    *string `json:"media_type,omitempty"`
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
			ep = sqlc.Episode{ID: "ep-" + uuid.NewString()[:8], ProjectID: proj.ID, Season: 1, EpisodeNum: 1, MediaType: "anime"}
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
		if in.Body.MediaType != nil {
			switch *in.Body.MediaType {
			case "anime", "series", "movie":
				ep.MediaType = *in.Body.MediaType
			default:
				ep.MediaType = "anime"
			}
		} else if ep.MediaType == "" {
			ep.MediaType = "anime"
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
			MediaType:    ep.MediaType,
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
