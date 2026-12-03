package export

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// WriteStemsZip packages project stems, .rpp, .otio, and extra manifest/subtitle files
// into a portable ZIP archive using strictly relative POSIX paths.
func WriteStemsZip(w io.Writer, projectRoot string, slug string, proj ProjectExport, extraFiles map[string][]byte) error {
	if err := ValidateExportPaths(proj); err != nil {
		return err
	}
	if slug == "" {
		slug = "project"
	}

	rpp, err := GenerateRPP(proj)
	if err != nil {
		return err
	}
	otioBytes, err := GenerateOTIO(proj)
	if err != nil {
		return err
	}

	zw := zip.NewWriter(w)
	defer func() { _ = zw.Close() }()

	writeBytes := func(relPath string, data []byte) error {
		f, err := zw.Create(relPath)
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	}

	if err := writeBytes(path.Join("exports", slug+".rpp"), []byte(rpp)); err != nil {
		return err
	}
	if err := writeBytes(path.Join("exports", slug+".otio"), otioBytes); err != nil {
		return err
	}

	extraKeys := make([]string, 0, len(extraFiles))
	for k := range extraFiles {
		extraKeys = append(extraKeys, k)
	}
	sort.Strings(extraKeys)
	for _, rel := range extraKeys {
		if strings.HasPrefix(rel, "/") || strings.Contains(rel, "..") || strings.Contains(rel, "\\") {
			return fmt.Errorf("export: invalid zip entry path %q", rel)
		}
		if err := writeBytes(rel, extraFiles[rel]); err != nil {
			return err
		}
	}

	seen := make(map[string]struct{})
	addRelFile := func(rel string) error {
		if rel == "" {
			return nil
		}
		if _, dup := seen[rel]; dup {
			return nil
		}
		seen[rel] = struct{}{}

		full := filepath.Join(projectRoot, filepath.FromSlash(rel))
		absRoot, err := filepath.Abs(projectRoot)
		if err != nil {
			return err
		}
		absFull, err := filepath.Abs(full)
		if err != nil {
			return err
		}
		if !strings.HasPrefix(absFull, absRoot+string(filepath.Separator)) {
			return fmt.Errorf("export: path %q escapes project root", rel)
		}

		src, err := os.Open(absFull)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		defer func() { _ = src.Close() }()

		dst, err := zw.Create(rel)
		if err != nil {
			return err
		}
		_, err = io.Copy(dst, src)
		return err
	}

	if proj.MERelPath != "" {
		if err := addRelFile(proj.MERelPath); err != nil {
			return err
		}
	}
	for _, tr := range proj.Tracks {
		for _, it := range tr.Items {
			if err := addRelFile(it.RelPath); err != nil {
				return err
			}
		}
	}

	return zw.Close()
}
