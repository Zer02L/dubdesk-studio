package api

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/audio"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func (s *Server) registerCueTakeRoutes() {
	type CueOut struct {
		Body CueDTO
	}
	type DeleteTakeIn struct {
		CueID  string `path:"cueId"`
		TakeID string `path:"takeId"`
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "delete-cue-take",
		Method:      http.MethodDelete,
		Path:        "/api/cues/{cueId}/takes/{takeId}",
		Summary:     "Delete a cue voice take and update active take",
		Tags:        []string{"Subtitles"},
	}, func(ctx context.Context, in *DeleteTakeIn) (*CueOut, error) {
		tk, err := s.deps.DB.ReadQ.GetCueTake(ctx, in.TakeID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, humaNotFound("take not found")
			}
			return nil, humaInternal(err)
		}
		if tk.CueID != in.CueID {
			return nil, humaNotFound("take does not belong to cue")
		}
		cue, err := s.deps.DB.ReadQ.GetCue(ctx, in.CueID)
		if err != nil {
			return nil, humaNotFound("cue not found")
		}
		proj, projErr := s.deps.DB.ReadQ.GetProject(ctx, cue.ProjectID)

		var updatedCue sqlc.Cue
		var remaining []sqlc.CueTake
		err = s.deps.DB.ExecTx(ctx, func(q *sqlc.Queries) error {
			if err := q.DeleteCueTake(ctx, in.TakeID); err != nil {
				return err
			}
			remaining, _ = q.ListTakesByCue(ctx, in.CueID)
			nextActive := cue.ActiveTakeID
			if nextActive == in.TakeID {
				nextActive = ""
				if len(remaining) > 0 {
					nextActive = remaining[0].ID
				}
			}
			var uerr error
			updatedCue, uerr = q.UpdateCue(ctx, sqlc.UpdateCueParams{
				CharacterID:   cue.CharacterID,
				StartMs:       cue.StartMs,
				EndMs:         cue.EndMs,
				Text:          cue.Text,
				SecondaryText: cue.SecondaryText,
				Status:        cue.Status,
				ActiveTakeID:  nextActive,
				ReviewNote:    cue.ReviewNote,
				SortOrder:     cue.SortOrder,
				ID:            cue.ID,
			})
			return uerr
		})
		if err != nil {
			return nil, humaInternal(err)
		}
		if projErr == nil {
			for _, rel := range []string{tk.WavRelPath, tk.OpusRelPath, tk.PeaksRelPath} {
				if rel != "" {
					if full, rerr := s.deps.ProjectFS.Resolve(proj.FolderName, rel); rerr == nil {
						_ = os.Remove(full)
					}
				}
			}
		}
		takes := make([]CueTakeDTO, 0, len(remaining))
		for _, r := range remaining {
			takes = append(takes, toCueTakeDTO(r))
		}
		return &CueOut{Body: toCueDTO(updatedCue, takes)}, nil
	})
}

func (s *Server) handleUploadCueTake(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cueID := chi.URLParam(r, "cueId")
	cue, err := s.deps.DB.ReadQ.GetCue(ctx, cueID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "cue not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	proj, err := s.deps.DB.ReadQ.GetProject(ctx, cue.ProjectID)
	if err != nil {
		http.Error(w, "project not found", http.StatusNotFound)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 128<<20)
	// #nosec G120 -- request body size bounded by http.MaxBytesReader above
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "missing multipart 'file'", http.StatusBadRequest)
		return
	}
	defer func() { _ = file.Close() }()

	actorID := strings.TrimSpace(r.FormValue("actor_id"))
	startOffsetMs := parseInt64OrZero(r.FormValue("start_offset_ms"))
	takeID := "take-" + uuid.NewString()[:8]

	ext := strings.ToLower(filepath.Ext(header.Filename))
	if ext == "" {
		ext = ".wav"
	}
	rawRel := path.Join("stems", "takes", takeID+ext)
	rawFull, err := s.deps.ProjectFS.Resolve(proj.FolderName, rawRel)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := os.MkdirAll(filepath.Dir(rawFull), 0o755); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	dst, err := os.Create(rawFull)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if _, err := io.Copy(dst, io.LimitReader(file, 32<<20)); err != nil {
		_ = dst.Close()
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	_ = dst.Close()

	wavRel := rawRel
	wavFull := rawFull
	opusRel := ""
	env := s.deps.MediaEnv.Detect(ctx)
	if ext != ".wav" && env.Available {
		candWav := path.Join("stems", "takes", takeID+".wav")
		if candFull, cerr := s.deps.ProjectFS.Resolve(proj.FolderName, candWav); cerr == nil {
			if exec.CommandContext(ctx, env.FFmpegPath, "-y", "-i", rawFull, "-ar", "48000", "-ac", "1", "-c:a", "pcm_s16le", candFull).Run() == nil {
				wavRel = candWav
				wavFull = candFull
			}
		}
	}

	var durMs int64
	peaksRel := ""
	if pd, dms, rerr := audio.ComputePeaksFromWAVFile(wavFull); rerr == nil && pd.SampleRate > 0 {
		durMs = dms
		candPeaks := path.Join("peaks", takeID+".peaks")
		if peaksFull, perr := s.deps.ProjectFS.Resolve(proj.FolderName, candPeaks); perr == nil {
			if pb, err := audio.EncodePeaks(pd); err == nil {
				if store.AtomicWriteFile(peaksFull, pb, 0o644) == nil {
					peaksRel = candPeaks
				}
			}
		}
	}

	if env.Available {
		candOpus := path.Join("stems", "takes", takeID+".opus")
		if opusFull, oerr := s.deps.ProjectFS.Resolve(proj.FolderName, candOpus); oerr == nil {
			if exec.CommandContext(ctx, env.FFmpegPath, "-y", "-i", wavFull, "-c:a", "libopus", "-b:a", "128k", opusFull).Run() == nil {
				opusRel = candOpus
			}
		}
	}

	var updatedCue sqlc.Cue
	err = s.deps.DB.ExecTx(ctx, func(q *sqlc.Queries) error {
		if _, err := q.CreateCueTake(ctx, sqlc.CreateCueTakeParams{
			ID:            takeID,
			CueID:         cue.ID,
			ActorID:       sql.NullString{String: actorID, Valid: actorID != ""},
			SessionID:     "take-upload",
			WavRelPath:    wavRel,
			OpusRelPath:   opusRel,
			PeaksRelPath:  peaksRel,
			StartOffsetMs: startOffsetMs,
			DurationMs:    durMs,
			CreatedAt:     time.Now().UnixMilli(),
		}); err != nil {
			return err
		}
		newStatus := cue.Status
		if newStatus == "" || newStatus == "pending" {
			newStatus = "recorded"
		}
		var uerr error
		updatedCue, uerr = q.UpdateCue(ctx, sqlc.UpdateCueParams{
			CharacterID:   cue.CharacterID,
			StartMs:       cue.StartMs,
			EndMs:         cue.EndMs,
			Text:          cue.Text,
			SecondaryText: cue.SecondaryText,
			Status:        newStatus,
			ActiveTakeID:  takeID,
			ReviewNote:    cue.ReviewNote,
			SortOrder:     cue.SortOrder,
			ID:            cue.ID,
		})
		return uerr
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	takeRows, _ := s.deps.DB.ReadQ.ListTakesByCue(ctx, cue.ID)
	takes := make([]CueTakeDTO, 0, len(takeRows))
	for _, tk := range takeRows {
		takes = append(takes, toCueTakeDTO(tk))
	}
	writeJSON(w, http.StatusOK, toCueDTO(updatedCue, takes))
}
