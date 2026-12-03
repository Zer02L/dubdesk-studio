package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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
