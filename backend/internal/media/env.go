package media

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// EnvStatus describes detected FFmpeg/ffprobe binaries and the chosen H.264 encoder.
type EnvStatus struct {
	Available   bool   `json:"available"`
	FFmpegPath  string `json:"ffmpeg_path,omitempty"`
	FFprobePath string `json:"ffprobe_path,omitempty"`
	Source      string `json:"source,omitempty"`
	HWEncoder   string `json:"hw_encoder"`
	Version     string `json:"version,omitempty"`
	InstallHint string `json:"install_hint,omitempty"`
}

type persistedMediaSettings struct {
	FFmpegPath  string `json:"ffmpeg_path,omitempty"`
	FFprobePath string `json:"ffprobe_path,omitempty"`
}

// Detector locates FFmpeg/ffprobe and probes hardware encoders once with caching.
type Detector struct {
	explicitFFmpeg       string
	explicitFFprobe      string
	explicitFromSettings bool
	dataDir              string
	savedFFmpeg          string
	savedFFprobe         string

	mu     sync.Mutex
	cached *EnvStatus
}

// NewDetector creates a media environment detector.
func NewDetector(ffmpegPath, ffprobePath string) *Detector {
	return &Detector{
		explicitFFmpeg:  strings.TrimSpace(ffmpegPath),
		explicitFFprobe: strings.TrimSpace(ffprobePath),
	}
}

// SetDataDir binds a persistent data directory, loads <dataDir>/settings.json, and resets the cache.
func (d *Detector) SetDataDir(dir string) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.dataDir = strings.TrimSpace(dir)
	d.savedFFmpeg = ""
	d.savedFFprobe = ""
	d.cached = nil

	if d.dataDir == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(d.dataDir, "settings.json"))
	if err != nil {
		return
	}
	var cfg persistedMediaSettings
	if err := json.Unmarshal(raw, &cfg); err == nil {
		d.savedFFmpeg = strings.TrimSpace(cfg.FFmpegPath)
		d.savedFFprobe = strings.TrimSpace(cfg.FFprobePath)
	}
}

// Configure updates or rescans FFmpeg/ffprobe paths at runtime and persists settings.json if dataDir is set.
func (d *Detector) Configure(ctx context.Context, ffmpegPath, ffprobePath string, rescanOnly bool) EnvStatus {
	d.mu.Lock()
	if !rescanOnly {
		d.explicitFFmpeg = strings.TrimSpace(ffmpegPath)
		d.explicitFFprobe = strings.TrimSpace(ffprobePath)
		d.explicitFromSettings = true
		d.savedFFmpeg = d.explicitFFmpeg
		d.savedFFprobe = d.explicitFFprobe
		if d.dataDir != "" {
			_ = writeSettingsAtomic(d.dataDir, persistedMediaSettings{
				FFmpegPath:  d.explicitFFmpeg,
				FFprobePath: d.explicitFFprobe,
			})
		}
	}
	d.cached = nil
	d.mu.Unlock()

	return d.Detect(ctx)
}

// FFmpegPath returns the currently resolved ffmpeg binary path in a thread-safe manner.
func (d *Detector) FFmpegPath() string {
	return d.Detect(context.Background()).FFmpegPath
}

// ResolvePaths resolves ffmpeg and ffprobe binary paths without executing them.
func (d *Detector) ResolvePaths() (string, string) {
	d.mu.Lock()
	if d.cached != nil {
		ff, fp := d.cached.FFmpegPath, d.cached.FFprobePath
		d.mu.Unlock()
		return ff, fp
	}
	explicitFF := d.explicitFFmpeg
	explicitFP := d.explicitFFprobe
	fromSettings := d.explicitFromSettings
	savedFF := d.savedFFmpeg
	savedFP := d.savedFFprobe
	dataDir := d.dataDir
	d.mu.Unlock()

	ffPath, _ := resolveFFmpegBinary(explicitFF, fromSettings, os.Getenv("DUBDESK_FFMPEG_PATH"), savedFF, dataDir)
	fpPath := resolveFFprobeBinary(explicitFP, os.Getenv("DUBDESK_FFPROBE_PATH"), savedFP, ffPath, dataDir)
	return ffPath, fpPath
}

// Detect inspects FFmpeg/ffprobe availability and caches the best H.264 encoder.
func (d *Detector) Detect(ctx context.Context) EnvStatus {
	d.mu.Lock()
	if d.cached != nil {
		res := *d.cached
		d.mu.Unlock()
		return res
	}
	explicitFF := d.explicitFFmpeg
	explicitFP := d.explicitFFprobe
	fromSettings := d.explicitFromSettings
	savedFF := d.savedFFmpeg
	savedFP := d.savedFFprobe
	dataDir := d.dataDir
	d.mu.Unlock()

	ffPath, ffSource := resolveFFmpegBinary(explicitFF, fromSettings, os.Getenv("DUBDESK_FFMPEG_PATH"), savedFF, dataDir)
	fpPath := resolveFFprobeBinary(explicitFP, os.Getenv("DUBDESK_FFPROBE_PATH"), savedFP, ffPath, dataDir)

	st := EnvStatus{
		FFmpegPath:  ffPath,
		FFprobePath: fpPath,
		Source:      ffSource,
		HWEncoder:   "libx264",
	}

	if ffPath == "" || fpPath == "" {
		st.Available = false
		st.InstallHint = installHintForOS()
		d.mu.Lock()
		d.cached = &st
		d.mu.Unlock()
		return st
	}

	st.Available = true
	st.Version = probeVersion(ctx, ffPath)
	st.HWEncoder = detectBestH264Encoder(ctx, ffPath)

	d.mu.Lock()
	d.cached = &st
	d.mu.Unlock()
	return st
}

func resolveFFmpegBinary(explicitFF string, fromSettings bool, envFF, savedFF, dataDir string) (string, string) {
	if explicitFF != "" {
		if p := resolveCandidate(explicitFF, "ffmpeg"); p != "" {
			src := "flag"
			if fromSettings {
				src = "settings"
			}
			return p, src
		}
	}
	if envFF != "" {
		if p := resolveCandidate(envFF, "ffmpeg"); p != "" {
			return p, "env"
		}
	}
	if savedFF != "" {
		if p := resolveCandidate(savedFF, "ffmpeg"); p != "" {
			return p, "settings"
		}
	}
	if p, err := exec.LookPath(binName("ffmpeg")); err == nil {
		return p, "path"
	}
	for _, localCand := range localBinaryCandidates("ffmpeg", dataDir) {
		if isRegularFile(localCand) {
			if abs, err := filepath.Abs(localCand); err == nil {
				return abs, "local"
			}
			return localCand, "local"
		}
	}
	if p := findNixStoreFFmpeg(); p != "" {
		return p, "nix-store"
	}
	return "", ""
}

func resolveFFprobeBinary(explicitFP, envFP, savedFP, ffPath, dataDir string) string {
	for _, cand := range []string{explicitFP, envFP, savedFP} {
		if cand != "" {
			if p := resolveCandidate(cand, "ffprobe"); p != "" {
				return p
			}
		}
	}
	if ffPath != "" {
		if sibling := findSiblingFFprobe(ffPath); sibling != "" {
			return sibling
		}
	}
	if p, err := exec.LookPath(binName("ffprobe")); err == nil {
		return p
	}
	for _, localCand := range localBinaryCandidates("ffprobe", dataDir) {
		if isRegularFile(localCand) {
			if abs, err := filepath.Abs(localCand); err == nil {
				return abs
			}
			return localCand
		}
	}
	return ""
}

func findSiblingFFprobe(ffPath string) string {
	probeName := binName("ffprobe")
	direct := filepath.Join(filepath.Dir(ffPath), probeName)
	if isRegularFile(direct) {
		if abs, err := filepath.Abs(direct); err == nil {
			return abs
		}
		return direct
	}
	if realPath, err := filepath.EvalSymlinks(ffPath); err == nil && realPath != ffPath {
		resolvedSibling := filepath.Join(filepath.Dir(realPath), probeName)
		if isRegularFile(resolvedSibling) {
			return resolvedSibling
		}
	}
	return ""
}

func resolveCandidate(candidate, baseName string) string {
	trimmed := strings.TrimSpace(candidate)
	if trimmed == "" {
		return ""
	}
	if info, err := os.Stat(trimmed); err == nil {
		if info.IsDir() {
			joined := filepath.Join(trimmed, binName(baseName))
			if isRegularFile(joined) {
				if abs, err := filepath.Abs(joined); err == nil {
					return abs
				}
				return joined
			}
			return ""
		}
		if abs, err := filepath.Abs(trimmed); err == nil {
			return abs
		}
		return trimmed
	}
	if p, err := exec.LookPath(trimmed); err == nil {
		return p
	}
	return ""
}

func localBinaryCandidates(baseName, dataDir string) []string {
	name := binName(baseName)
	var out []string
	if dataDir != "" {
		out = append(out, filepath.Join(dataDir, "bin", name))
	}
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		out = append(out,
			filepath.Join(exeDir, name),
			filepath.Join(exeDir, "bin", name),
		)
	}
	return out
}

func findNixStoreFFmpeg() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	if st, err := os.Stat("/nix/store"); err != nil || !st.IsDir() {
		return ""
	}
	matches, err := filepath.Glob("/nix/store/*-ffmpeg*-bin/bin/ffmpeg")
	if err != nil || len(matches) == 0 {
		return ""
	}
	var valid []string
	for _, m := range matches {
		if isRegularFile(m) && isRegularFile(filepath.Join(filepath.Dir(m), "ffprobe")) {
			valid = append(valid, m)
		}
	}
	if len(valid) == 0 {
		return ""
	}
	sort.Slice(valid, func(i, j int) bool {
		pkgI := nixPkgName(valid[i])
		pkgJ := nixPkgName(valid[j])
		headlessI := strings.Contains(pkgI, "-headless-")
		headlessJ := strings.Contains(pkgJ, "-headless-")
		if headlessI != headlessJ {
			return !headlessI
		}
		return pkgI > pkgJ
	})
	return valid[0]
}

func nixPkgName(ffmpegBinPath string) string {
	// /nix/store/<hash>-<pkg>/bin/ffmpeg -> <pkg>
	storeDir := filepath.Base(filepath.Dir(filepath.Dir(ffmpegBinPath)))
	if _, pkg, ok := strings.Cut(storeDir, "-"); ok {
		return pkg
	}
	return storeDir
}

func binName(base string) string {
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(base), ".exe") {
		return base + ".exe"
	}
	return base
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func writeSettingsAtomic(dataDir string, cfg persistedMediaSettings) error {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := filepath.Join(dataDir, "settings.json.tmp")
	dst := filepath.Join(dataDir, "settings.json")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func probeVersion(ctx context.Context, ffmpegPath string) string {
	pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(pctx, ffmpegPath, "-version")
	cmd.WaitDelay = 500 * time.Millisecond
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	firstLine, _, _ := strings.Cut(string(out), "\n")
	return strings.TrimSpace(firstLine)
}

func detectBestH264Encoder(ctx context.Context, ffmpegPath string) string {
	pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(pctx, ffmpegPath, "-hide_banner", "-encoders")
	cmd.WaitDelay = 500 * time.Millisecond
	out, err := cmd.Output()
	if err != nil {
		return "libx264"
	}
	encodersText := string(out)

	candidates := []string{"h264_nvenc", "h264_vaapi", "h264_videotoolbox", "h264_qsv"}
	for _, enc := range candidates {
		if !strings.Contains(encodersText, enc) {
			continue
		}
		if probeEncoderWorks(ctx, ffmpegPath, enc) {
			return enc
		}
	}
	return "libx264"
}

func probeEncoderWorks(ctx context.Context, ffmpegPath, encoder string) bool {
	pctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	args := []string{
		"-v", "quiet",
		"-f", "lavfi", "-i", "color=c=black:s=64x64:d=0.1",
		"-frames:v", "1",
		"-c:v", encoder,
		"-f", "null", "-",
	}
	cmd := exec.CommandContext(pctx, ffmpegPath, args...)
	cmd.WaitDelay = 500 * time.Millisecond
	return cmd.Run() == nil
}

func installHintForOS() string {
	switch runtime.GOOS {
	case "windows":
		return "Установите FFmpeg: winget install Gyan.FFmpeg или укажите путь в настройках UI"
	case "darwin":
		return "Установите FFmpeg: brew install ffmpeg или укажите путь в настройках UI"
	default:
		return "Установите FFmpeg (apt/pacman/nix), запустите через ./start.sh или укажите путь в настройках UI / --ffmpeg-path"
	}
}
