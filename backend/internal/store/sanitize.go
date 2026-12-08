package store

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

var windowsReservedNames = map[string]struct{}{
	"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
	"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {}, "COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
	"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {}, "LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
}

// SanitizeSlug turns a title into a cross-platform Windows/POSIX safe slug up to 80 runes
// and appends _<shortID> when shortID is provided.
func SanitizeSlug(title, shortID string) string {
	var b strings.Builder
	prevUnderscore := false

	for _, r := range strings.TrimSpace(title) {
		switch {
		case r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' || r == '/' || r == '\\':
			if !prevUnderscore && b.Len() > 0 {
				b.WriteByte('_')
				prevUnderscore = true
			}
		case unicode.IsControl(r):
			continue
		case unicode.IsSpace(r):
			if !prevUnderscore && b.Len() > 0 {
				b.WriteByte('_')
				prevUnderscore = true
			}
		default:
			b.WriteRune(r)
			prevUnderscore = (r == '_')
		}
	}

	slug := strings.Trim(b.String(), "._ ")
	if slug == "" {
		slug = "project"
	}

	// Trim to max 80 runes safely.
	runes := []rune(slug)
	if len(runes) > 80 {
		slug = strings.Trim(string(runes[:80]), "._ ")
		if slug == "" {
			slug = "project"
		}
	}

	// Guard Windows reserved device names (with or without extension).
	upperBase := strings.ToUpper(strings.Split(slug, ".")[0])
	if _, reserved := windowsReservedNames[upperBase]; reserved {
		slug = "proj_" + slug
	}

	var shortBuf strings.Builder
	for _, r := range shortID {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			shortBuf.WriteRune(r)
		}
	}
	if shortClean := shortBuf.String(); shortClean != "" {
		return slug + "_" + shortClean
	}
	return slug
}

// ValidateRelPath verifies rel is a non-empty relative POSIX path without traversal,
// backslashes, NUL bytes, or Windows drive prefixes.
func ValidateRelPath(rel string) (string, error) {
	if rel == "" {
		return "", errors.New("store: relative path must not be empty")
	}
	if strings.ContainsRune(rel, '\x00') {
		return "", fmt.Errorf("store: relative path %q must not contain NUL bytes", rel)
	}
	if strings.ContainsRune(rel, '\\') {
		return "", fmt.Errorf("store: relative path %q must use POSIX '/' separators", rel)
	}
	if strings.HasPrefix(rel, "/") {
		return "", fmt.Errorf("store: path %q must be relative", rel)
	}
	if len(rel) >= 2 && unicode.IsLetter(rune(rel[0])) && rel[1] == ':' {
		return "", fmt.Errorf("store: path %q must not contain drive prefix", rel)
	}
	cleaned := path.Clean(rel)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("store: path %q escapes project root", rel)
	}
	return cleaned, nil
}

// AtomicWriteFile writes data to a temporary sibling file, fsyncs it, and renames it
// into place with short retries to tolerate transient Windows ERROR_SHARING_VIOLATION locks.
func AtomicWriteFile(targetPath string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("store: mkdir %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("store: create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = os.Remove(tmpPath)
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("store: write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("store: sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("store: close temp file: %w", err)
	}
	if err := os.Chmod(tmpPath, perm); err != nil {
		return fmt.Errorf("store: chmod temp file: %w", err)
	}

	backoffs := []time.Duration{50 * time.Millisecond, 75 * time.Millisecond, 100 * time.Millisecond, 125 * time.Millisecond, 150 * time.Millisecond}
	var renameErr error
	for attempt := 0; attempt <= len(backoffs); attempt++ {
		renameErr = os.Rename(tmpPath, targetPath)
		if renameErr == nil {
			return nil
		}
		if attempt < len(backoffs) {
			time.Sleep(backoffs[attempt])
		}
	}
	return fmt.Errorf("store: atomic rename to %s failed after retries: %w", targetPath, renameErr)
}
