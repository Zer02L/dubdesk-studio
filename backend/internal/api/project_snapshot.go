package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/media"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
)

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
			MediaType:    ep.MediaType,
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

	subsUnattributed, subsLegacyGuessed, _ := s.detectSubtitleAttributionState(proj, cueRows)
	var sourceMetrics *subtitles.SubtitleSourceMetrics
	if newestPath, newestInfo := s.findNewestWorkingSubtitleFile(proj.FolderName); newestPath != "" && newestInfo != nil && newestInfo.Size() <= subAttrMaxFileBytes {
		ext := strings.ToLower(filepath.Ext(newestPath))
		if ext == ".ass" || ext == ".ssa" {
			if raw, rerr := os.ReadFile(newestPath); rerr == nil { // #nosec G304 -- newestPath resolved and contained via ProjectFS.Resolve
				sourceMetrics = subtitles.ExtractASSSourceMetrics(raw)
			}
		}
	}

	return &ProjectSnapshotDTO{
		Project:                toProjectDTO(proj),
		Episode:                epDTO,
		MediaAssets:            mediaAssets,
		Actors:                 actors,
		Characters:             chars,
		Cues:                   cues,
		AudioTracks:            tracks,
		SubtitleStyles:         styles,
		RenderJobs:             jobs,
		Fonts:                  fonts,
		SubtitlesUnattributed:  subsUnattributed,
		SubtitlesLegacyGuessed: subsLegacyGuessed,
		SubtitleSourceMetrics:  sourceMetrics,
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
