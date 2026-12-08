package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
)

func TestSanitizeSlug(t *testing.T) {
	tests := []struct {
		title   string
		shortID string
		want    string
	}{
		{"Re:Zero kara Hajimeru", "abc123", "Re_Zero_kara_Hajimeru_abc123"},
		{"Steins;Gate?", "x1", "Steins;Gate_x1"},
		{"CON", "1", "proj_CON_1"},
		{"NUL.txt", "2", "proj_NUL.txt_2"},
		{"  foo...   ", "99", "foo_99"},
		{`a<b>c:d"e/f\g|h?i*j`, "id", "a_b_c_d_e_f_g_h_i_j_id"},
		{strings.Repeat("a", 120), "s1", strings.Repeat("a", 80) + "_s1"},
	}

	for _, tc := range tests {
		got := SanitizeSlug(tc.title, tc.shortID)
		if got != tc.want {
			t.Fatalf("SanitizeSlug(%q, %q) = %q, want %q", tc.title, tc.shortID, got, tc.want)
		}
	}
}

func TestValidateRelPathAndResolve(t *testing.T) {
	tmp := t.TempDir()
	pfs, err := NewProjectFS(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pfs.EnsureLayout("demo_01"); err != nil {
		t.Fatal(err)
	}

	valid, err := pfs.Resolve("demo_01", "stems/session_1/actor1.wav")
	if err != nil {
		t.Fatalf("expected valid resolve, got error: %v", err)
	}
	if !strings.HasSuffix(valid, filepath.Join("demo_01", "stems", "session_1", "actor1.wav")) {
		t.Fatalf("unexpected resolved path: %s", valid)
	}

	invalidPaths := []string{
		"",
		"/etc/passwd",
		`C:\Windows\system32`,
		`stems\back.wav`,
		"../other/secret.wav",
		"stems/../../outside.txt",
	}
	for _, p := range invalidPaths {
		if _, err := pfs.Resolve("demo_01", p); err == nil {
			t.Fatalf("expected error for invalid rel path %q", p)
		}
	}
}

func TestAtomicWriteAndManifest(t *testing.T) {
	tmp := t.TempDir()
	pfs, err := NewProjectFS(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pfs.EnsureLayout("cowboy_01"); err != nil {
		t.Fatal(err)
	}

	m := ProjectManifest{
		ID:         "p1",
		Slug:       "cowboy",
		FolderName: "cowboy_01",
		TitleRu:    "Ковбой Бибоп",
		TitleEn:    "Cowboy Bebop",
		FPSNum:     24000,
		FPSDen:     1001,
		DurationMs: 1440000,
	}
	if err := pfs.WriteManifest("cowboy_01", m); err != nil {
		t.Fatal(err)
	}
	got, err := pfs.ReadManifest("cowboy_01")
	if err != nil {
		t.Fatal(err)
	}
	if got.TitleRu != m.TitleRu || got.FPSNum != 24000 || got.FPSDen != 1001 {
		t.Fatalf("manifest mismatch: %+v", got)
	}
}

func TestDBConcurrentWriterReadersNoSQLiteBusy(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "dubdesk.sqlite")
	db, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	now := time.Now().UnixMilli()
	_, err = db.WriteQ.CreateProject(ctx, sqlc.CreateProjectParams{
		ID:         "proj-1",
		Slug:       "test",
		FolderName: "test_1",
		TitleRu:    "Тест",
		TitleEn:    "Test",
		FpsNum:     24000,
		FpsDen:     1001,
		DurationMs: 60000,
		CreatedAt:  now,
		UpdatedAt:  now,
	})
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 40)

	// 10 writer goroutines inserting cues concurrently
	for i := range 10 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := range 5 {
				_, werr := db.WriteQ.CreateCue(ctx, sqlc.CreateCueParams{
					ID:        filepath.ToSlash(filepath.Join("c", string(rune('a'+idx)), string(rune('0'+j)))),
					ProjectID: "proj-1",
					StartMs:   int64(idx*1000 + j*100),
					EndMs:     int64(idx*1000 + j*100 + 500),
					Text:      "Line",
					Status:    "pending",
					SortOrder: int64(idx*10 + j),
				})
				if werr != nil {
					errCh <- werr
					return
				}
			}
		}(i)
	}

	// 10 reader goroutines reading cues concurrently
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 10 {
				if _, rerr := db.ReadQ.ListCuesByProject(ctx, "proj-1"); rerr != nil {
					errCh <- rerr
					return
				}
			}
		}()
	}

	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatalf("unexpected concurrent SQLite error: %v", e)
	}

	cues, err := db.ReadQ.ListCuesByProject(ctx, "proj-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(cues) != 50 {
		t.Fatalf("expected 50 cues, got %d", len(cues))
	}
}

func TestReaperWatcherDebounce(t *testing.T) {
	tmp := t.TempDir()
	watchDir := filepath.Join(tmp, "reaper_watch")

	detected := make(chan ReaperEvent, 4)
	rw, err := NewReaperWatcher(80*time.Millisecond, func(ev ReaperEvent) {
		detected <- ev
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := rw.WatchProject("proj-1", "demo_1", watchDir); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = rw.Run(ctx) }()

	masterPath := filepath.Join(watchDir, "master_dub.wav")
	if err := os.WriteFile(masterPath, []byte("RIFF0000"), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(masterPath, []byte("RIFF0000WAVEfmt "), 0o644); err != nil {
		t.Fatal(err)
	}

	select {
	case ev := <-detected:
		if ev.RelPath != "reaper_watch/master_dub.wav" || ev.ProjectID != "proj-1" {
			t.Fatalf("unexpected reaper event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for reaper_watch event")
	}
}

func TestPerfIndexesExplainQueryPlan(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "dubdesk.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	now := time.Now().UnixMilli()
	if _, err := db.WriteQ.CreateProject(ctx, sqlc.CreateProjectParams{
		ID:         "p1",
		Slug:       "p1",
		FolderName: "p1",
		TitleRu:    "Тест",
		TitleEn:    "Test",
		FpsNum:     24000,
		FpsDen:     1001,
		DurationMs: 60000,
		CreatedAt:  now,
		UpdatedAt:  now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.WriteQ.CreateActor(ctx, sqlc.CreateActorParams{ID: "a1", ProjectID: "p1", Name: "Actor 1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.WriteQ.CreateCharacter(ctx, sqlc.CreateCharacterParams{ID: "ch1", ProjectID: "p1", Name: "Char 1", AliasesJson: "[]"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.WriteQ.CreateCue(ctx, sqlc.CreateCueParams{ID: "c1", ProjectID: "p1", CharacterID: sql.NullString{String: "ch1", Valid: true}, StartMs: 100, EndMs: 500, Text: "Hi", Status: "pending"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.WriteQ.CreateCueTake(ctx, sqlc.CreateCueTakeParams{ID: "tk1", CueID: "c1", WavRelPath: "stems/tk1.wav", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.WriteQ.CreateSubtitleStyle(ctx, sqlc.CreateSubtitleStyleParams{ID: "st1", ProjectID: "p1", Name: "Default", IsActive: 1, IsBuiltin: 1, StyleJson: "{}"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.WriteQ.CreateMediaAsset(ctx, sqlc.CreateMediaAssetParams{ID: "m1", ProjectID: "p1", Kind: "original_video", RelPath: "media/v.mkv", CodecInfoJson: "{}", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}

	checks := []struct {
		name           string
		query          string
		args           []any
		forbidTempTree bool
	}{
		{
			name:           "ListCuesByProject",
			query:          "SELECT * FROM cues WHERE project_id = ? ORDER BY start_ms ASC, sort_order ASC",
			args:           []any{"p1"},
			forbidTempTree: true,
		},
		{
			name:           "ListTakesByCue",
			query:          "SELECT * FROM cue_takes WHERE cue_id = ? ORDER BY created_at DESC",
			args:           []any{"c1"},
			forbidTempTree: true,
		},
		{
			name:           "ListTakesByProject",
			query:          "SELECT ct.* FROM cue_takes ct INNER JOIN cues c ON c.id = ct.cue_id WHERE c.project_id = ? ORDER BY ct.created_at DESC",
			args:           []any{"p1"},
			forbidTempTree: false,
		},
		{
			name:           "ListCharactersByProject",
			query:          "SELECT * FROM characters WHERE project_id = ? ORDER BY rowid ASC",
			args:           []any{"p1"},
			forbidTempTree: true,
		},
		{
			name:           "ListActorsByProject",
			query:          "SELECT * FROM actors WHERE project_id = ? ORDER BY name ASC",
			args:           []any{"p1"},
			forbidTempTree: true,
		},
		{
			name:           "ListSubtitleStylesByProject",
			query:          "SELECT * FROM subtitle_styles WHERE project_id = ? ORDER BY is_builtin DESC, name ASC",
			args:           []any{"p1"},
			forbidTempTree: true,
		},
		{
			name:           "GetLatestMediaAssetByKind",
			query:          "SELECT * FROM media_assets WHERE project_id = ? AND kind = ? ORDER BY created_at DESC LIMIT 1",
			args:           []any{"p1", "original_video"},
			forbidTempTree: true,
		},
	}

	for _, tc := range checks {
		var plans []string
		err := func() error {
			rows, err := db.Reader.QueryContext(ctx, "EXPLAIN QUERY PLAN "+tc.query, tc.args...)
			if err != nil {
				return fmt.Errorf("%s explain failed: %w", tc.name, err)
			}
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var id, parent, notused int
				var detail string
				if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
					return err
				}
				plans = append(plans, detail)
			}
			return rows.Err()
		}()
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(plans, " | ")
		if strings.Contains(joined, "SCAN ") {
			t.Fatalf("%s unexpectedly performs table SCAN: %s", tc.name, joined)
		}
		if tc.forbidTempTree && strings.Contains(joined, "USE TEMP B-TREE") {
			t.Fatalf("%s unexpectedly uses TEMP B-TREE: %s", tc.name, joined)
		}
	}
}

func TestShiftCuesAndSwapLanguagesBulkSQL(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "dubdesk.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	now := time.Now().UnixMilli()
	if _, err := db.WriteQ.CreateProject(ctx, sqlc.CreateProjectParams{
		ID:         "p1",
		Slug:       "p1",
		FolderName: "p1",
		TitleRu:    "Тест",
		TitleEn:    "Test",
		FpsNum:     24000,
		FpsDen:     1001,
		DurationMs: 60000,
		CreatedAt:  now,
		UpdatedAt:  now,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := db.WriteQ.CreateCue(ctx, sqlc.CreateCueParams{
		ID: "c1", ProjectID: "p1", StartMs: 100, EndMs: 500, Text: "Привет", SecondaryText: "Hello", Status: "pending", SortOrder: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.WriteQ.CreateCue(ctx, sqlc.CreateCueParams{
		ID: "c2", ProjectID: "p1", StartMs: 100, EndMs: 250, Text: "Только RU", SecondaryText: "   ", Status: "pending", SortOrder: 2,
	}); err != nil {
		t.Fatal(err)
	}

	if err := db.WriteQ.ShiftCuesByProject(ctx, sqlc.ShiftCuesByProjectParams{
		DeltaMs:   -300,
		ProjectID: "p1",
	}); err != nil {
		t.Fatal(err)
	}

	c1, err := db.ReadQ.GetCue(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if c1.StartMs != 0 || c1.EndMs != 200 {
		t.Fatalf("expected c1 clamped to (0, 200), got (%d, %d)", c1.StartMs, c1.EndMs)
	}
	c2, err := db.ReadQ.GetCue(ctx, "c2")
	if err != nil {
		t.Fatal(err)
	}
	if c2.StartMs != 0 || c2.EndMs != 100 {
		t.Fatalf("expected c2 clamped to (0, 100), got (%d, %d)", c2.StartMs, c2.EndMs)
	}

	if err := db.WriteQ.SwapCueLanguagesByProject(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	c1After, _ := db.ReadQ.GetCue(ctx, "c1")
	if c1After.Text != "Hello" || c1After.SecondaryText != "Привет" {
		t.Fatalf("expected c1 swapped languages, got text=%q secondary=%q", c1After.Text, c1After.SecondaryText)
	}
	c2After, _ := db.ReadQ.GetCue(ctx, "c2")
	if c2After.Text != "Только RU" || c2After.SecondaryText != "   " {
		t.Fatalf("expected c2 untouched when secondary_text blank, got text=%q secondary=%q", c2After.Text, c2After.SecondaryText)
	}
}

func FuzzValidateRelPathAndSlug(f *testing.F) {
	seeds := []struct {
		rel     string
		title   string
		shortID string
	}{
		{"media/video.mp4", "Cowboy Bebop", "abc123"},
		{"../etc/passwd", "CON", "1"},
		{"a/../../b", "Ковбой Бибоп: Серия 1", "id/2"},
		{`C:\Windows\win.ini`, "", ".."},
		{"foo\x00bar", "a\x00b", "x\x00y"},
		{"", "...", "s1"},
		{".", "   ", ""},
		{"..", "NUL.txt", "99"},
	}
	for _, s := range seeds {
		f.Add(s.rel, s.title, s.shortID)
	}

	f.Fuzz(func(t *testing.T, rel, title, shortID string) {
		if clean, err := ValidateRelPath(rel); err == nil {
			if clean == "" || clean == "." || clean == ".." {
				t.Fatalf("unexpected clean path %q for %q", clean, rel)
			}
			if strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") {
				t.Fatalf("path %q escaped project root: %q", rel, clean)
			}
			if strings.ContainsAny(clean, "\\\x00") {
				t.Fatalf("path %q contains backslash or NUL: %q", rel, clean)
			}
			if len(clean) >= 2 && unicode.IsLetter(rune(clean[0])) && clean[1] == ':' {
				t.Fatalf("path %q retains drive prefix: %q", rel, clean)
			}
		}

		slug := SanitizeSlug(title, shortID)
		if slug == "" {
			t.Fatalf("SanitizeSlug(%q, %q) returned empty string", title, shortID)
		}
		if strings.ContainsAny(slug, `/\:*?"<>|`+"\x00") {
			t.Fatalf("SanitizeSlug(%q, %q) contains unsafe characters: %q", title, shortID, slug)
		}
		if _, err := ValidateRelPath(slug); err != nil {
			t.Fatalf("SanitizeSlug(%q, %q) = %q failed ValidateRelPath: %v", title, shortID, slug, err)
		}
	})
}
