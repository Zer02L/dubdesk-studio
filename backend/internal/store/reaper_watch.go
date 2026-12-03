package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

var allowedReaperExts = map[string]struct{}{
	".wav":  {},
	".flac": {},
	".ogg":  {},
	".opus": {},
	".mp3":  {},
}

// ReaperEvent describes a stabilized audio master file detected in reaper_watch/.
type ReaperEvent struct {
	ProjectID  string
	FolderName string
	RelPath    string
	FullPath   string
	SizeBytes  int64
}

// ReaperWatcher watches project reaper_watch/ directories with a 400 ms debounce
// and size-stabilization check before emitting detected DAW master renders.
type ReaperWatcher struct {
	watcher  *fsnotify.Watcher
	debounce time.Duration
	onMaster func(ReaperEvent)

	mu      sync.Mutex
	dirs    map[string]watchTarget // watchDir -> project metadata
	pending map[string]*pendingFile
}

type watchTarget struct {
	projectID  string
	folderName string
}

type pendingFile struct {
	timer     *time.Timer
	lastSize  int64
	target    watchTarget
	fullPath  string
	relPath   string
}

// NewReaperWatcher creates a cross-platform fsnotify watcher with 400ms debounce.
func NewReaperWatcher(debounce time.Duration, onMaster func(ReaperEvent)) (*ReaperWatcher, error) {
	if debounce <= 0 {
		debounce = 400 * time.Millisecond
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	return &ReaperWatcher{
		watcher:  w,
		debounce: debounce,
		onMaster: onMaster,
		dirs:     make(map[string]watchTarget),
		pending:  make(map[string]*pendingFile),
	}, nil
}

// WatchProject registers a project's reaper_watch directory.
func (rw *ReaperWatcher) WatchProject(projectID, folderName, watchDir string) error {
	absDir, err := filepath.Abs(watchDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return err
	}

	rw.mu.Lock()
	defer rw.mu.Unlock()
	if _, exists := rw.dirs[absDir]; exists {
		return nil
	}
	if err := rw.watcher.Add(absDir); err != nil {
		return err
	}
	rw.dirs[absDir] = watchTarget{projectID: projectID, folderName: folderName}
	return nil
}

// Run processes filesystem events until ctx is cancelled.
func (rw *ReaperWatcher) Run(ctx context.Context) error {
	defer rw.closePendingTimers()
	for {
		select {
		case <-ctx.Done():
			return rw.watcher.Close()
		case ev, ok := <-rw.watcher.Events:
			if !ok {
				return nil
			}
			if ev.Has(fsnotify.Create) || ev.Has(fsnotify.Write) || ev.Has(fsnotify.Rename) {
				rw.scheduleCheck(ev.Name)
			}
		case _, ok := <-rw.watcher.Errors:
			if !ok {
				return nil
			}
		}
	}
}

func (rw *ReaperWatcher) scheduleCheck(filePath string) {
	ext := strings.ToLower(filepath.Ext(filePath))
	if _, ok := allowedReaperExts[ext]; !ok {
		return
	}
	base := filepath.Base(filePath)
	if strings.HasPrefix(base, ".") {
		return
	}

	absFile, err := filepath.Abs(filePath)
	if err != nil {
		return
	}
	dir := filepath.Dir(absFile)

	rw.mu.Lock()
	defer rw.mu.Unlock()
	target, ok := rw.dirs[dir]
	if !ok {
		return
	}

	info, err := os.Stat(absFile)
	if err != nil || info.IsDir() {
		return
	}

	rel := filepath.ToSlash(filepath.Join("reaper_watch", base))
	if pf, exists := rw.pending[absFile]; exists {
		pf.timer.Stop()
		pf.lastSize = info.Size()
		pf.timer = time.AfterFunc(rw.debounce, func() {
			rw.checkStabilized(absFile)
		})
		return
	}

	rw.pending[absFile] = &pendingFile{
		lastSize: info.Size(),
		target:   target,
		fullPath: absFile,
		relPath:  rel,
		timer: time.AfterFunc(rw.debounce, func() {
			rw.checkStabilized(absFile)
		}),
	}
}

func (rw *ReaperWatcher) checkStabilized(absFile string) {
	rw.mu.Lock()
	pf, exists := rw.pending[absFile]
	if !exists {
		rw.mu.Unlock()
		return
	}
	info, err := os.Stat(absFile)
	if err != nil || info.IsDir() || info.Size() == 0 {
		delete(rw.pending, absFile)
		rw.mu.Unlock()
		return
	}
	if info.Size() != pf.lastSize {
		pf.lastSize = info.Size()
		pf.timer = time.AfterFunc(rw.debounce, func() {
			rw.checkStabilized(absFile)
		})
		rw.mu.Unlock()
		return
	}
	delete(rw.pending, absFile)
	cb := rw.onMaster
	ev := ReaperEvent{
		ProjectID:  pf.target.projectID,
		FolderName: pf.target.folderName,
		RelPath:    pf.relPath,
		FullPath:   pf.fullPath,
		SizeBytes:  info.Size(),
	}
	rw.mu.Unlock()

	if cb != nil {
		cb(ev)
	}
}

func (rw *ReaperWatcher) closePendingTimers() {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	for k, pf := range rw.pending {
		pf.timer.Stop()
		delete(rw.pending, k)
	}
}
