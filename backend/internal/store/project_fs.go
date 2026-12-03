package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var projectSubdirs = []string{
	"media/proxy_stream",
	"subtitles/fonts",
	"stems",
	"peaks",
	"exports",
	"reaper_watch",
}

// ProjectManifest mirrors project.json at the root of a portable project directory.
// All paths stored in this manifest must be relative POSIX paths.
type ProjectManifest struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`
	Slug          string `json:"slug"`
	FolderName    string `json:"folder_name"`
	TitleRu       string `json:"title_ru"`
	TitleEn       string `json:"title_en"`
	FPSNum        int64  `json:"fps_num"`
	FPSDen        int64  `json:"fps_den"`
	DurationMs    int64  `json:"duration_ms"`
	CreatedAt     int64  `json:"created_at"`
	UpdatedAt     int64  `json:"updated_at"`
}

// ProjectFS owns disk paths under <dataDir>/projects/<folderName>.
type ProjectFS struct {
	ProjectsRoot string
}

// NewProjectFS creates a ProjectFS anchored at <dataDir>/projects.
func NewProjectFS(dataDir string) (*ProjectFS, error) {
	absRoot, err := filepath.Abs(filepath.Join(dataDir, "projects"))
	if err != nil {
		return nil, fmt.Errorf("store: resolve projects root: %w", err)
	}
	if err := os.MkdirAll(absRoot, 0o755); err != nil {
		return nil, fmt.Errorf("store: create projects root: %w", err)
	}
	return &ProjectFS{ProjectsRoot: absRoot}, nil
}

// EnsureLayout creates the standard portable directory tree for folderName.
func (p *ProjectFS) EnsureLayout(folderName string) (string, error) {
	projRoot, err := p.ProjectDir(folderName)
	if err != nil {
		return "", err
	}
	for _, sub := range projectSubdirs {
		if err := os.MkdirAll(filepath.Join(projRoot, filepath.FromSlash(sub)), 0o755); err != nil {
			return "", fmt.Errorf("store: create subdir %s: %w", sub, err)
		}
	}
	return projRoot, nil
}

// ProjectDir returns the verified absolute path of a project folder.
func (p *ProjectFS) ProjectDir(folderName string) (string, error) {
	cleanFolder, err := ValidateRelPath(folderName)
	if err != nil {
		return "", err
	}
	if strings.ContainsRune(cleanFolder, '/') {
		return "", fmt.Errorf("store: folder name %q must be a single segment", folderName)
	}
	joined := filepath.Join(p.ProjectsRoot, cleanFolder)
	absJoined, err := filepath.Abs(joined)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(absJoined, p.ProjectsRoot+string(filepath.Separator)) {
		return "", fmt.Errorf("store: folder %q escapes projects root", folderName)
	}
	return absJoined, nil
}

// Resolve translates a relative POSIX path inside a project into a containment-checked OS path.
func (p *ProjectFS) Resolve(folderName, relPath string) (string, error) {
	projDir, err := p.ProjectDir(folderName)
	if err != nil {
		return "", err
	}
	cleanRel, err := ValidateRelPath(relPath)
	if err != nil {
		return "", err
	}
	full := filepath.Join(projDir, filepath.FromSlash(cleanRel))
	absFull, err := filepath.Abs(full)
	if err != nil {
		return "", err
	}
	if absFull != projDir && !strings.HasPrefix(absFull, projDir+string(filepath.Separator)) {
		return "", fmt.Errorf("store: resolved path %q escapes project directory", relPath)
	}
	return absFull, nil
}

// WriteManifest atomically writes project.json into the project directory.
func (p *ProjectFS) WriteManifest(folderName string, manifest ProjectManifest) error {
	if manifest.SchemaVersion == 0 {
		manifest.SchemaVersion = 1
	}
	manifestPath, err := p.Resolve(folderName, "project.json")
	if err != nil {
		return err
	}
	payload, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("store: marshal project.json: %w", err)
	}
	payload = append(payload, '\n')
	return AtomicWriteFile(manifestPath, payload, 0o644)
}

// ReadManifest reads project.json from a project directory.
func (p *ProjectFS) ReadManifest(folderName string) (*ProjectManifest, error) {
	manifestPath, err := p.Resolve(folderName, "project.json")
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("store: read project.json: %w", err)
	}
	var manifest ProjectManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, fmt.Errorf("store: decode project.json: %w", err)
	}
	return &manifest, nil
}
