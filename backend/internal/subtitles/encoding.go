package subtitles

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

// DecodeBytes decodes subtitle bytes into UTF-8 text.
// When hint is empty or "auto", it checks UTF-8 BOM, UTF-16 LE/BE BOM, UTF-8 validity,
// and falls back to windows-1251 for legacy Cyrillic subtitle files.
func DecodeBytes(raw []byte, hint string) (string, string, error) {
	normHint := strings.ToLower(strings.TrimSpace(hint))
	switch normHint {
	case "utf-8", "utf8":
		trimmed := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
		return normalizeLineEndings(string(trimmed)), "utf-8", nil
	case "windows-1251", "cp1251", "win1251":
		decoded, err := decodeWithTransformer(raw, charmap.Windows1251.NewDecoder())
		if err != nil {
			return "", "", fmt.Errorf("subtitles: decode windows-1251: %w", err)
		}
		return normalizeLineEndings(decoded), "windows-1251", nil
	case "utf-16le", "utf16le":
		dec := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder()
		decoded, err := decodeWithTransformer(raw, dec)
		if err != nil {
			return "", "", fmt.Errorf("subtitles: decode utf-16le: %w", err)
		}
		return normalizeLineEndings(strings.TrimPrefix(decoded, "\uFEFF")), "utf-16le", nil
	case "utf-16be", "utf16be":
		dec := unicode.UTF16(unicode.BigEndian, unicode.UseBOM).NewDecoder()
		decoded, err := decodeWithTransformer(raw, dec)
		if err != nil {
			return "", "", fmt.Errorf("subtitles: decode utf-16be: %w", err)
		}
		return normalizeLineEndings(strings.TrimPrefix(decoded, "\uFEFF")), "utf-16be", nil
	}

	// Auto-detect BOM first.
	if bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		return normalizeLineEndings(string(raw[3:])), "utf-8-bom", nil
	}
	if bytes.HasPrefix(raw, []byte{0xFF, 0xFE}) {
		dec := unicode.UTF16(unicode.LittleEndian, unicode.ExpectBOM).NewDecoder()
		decoded, err := decodeWithTransformer(raw, dec)
		if err != nil {
			return "", "", fmt.Errorf("subtitles: decode utf-16le bom: %w", err)
		}
		return normalizeLineEndings(strings.TrimPrefix(decoded, "\uFEFF")), "utf-16le", nil
	}
	if bytes.HasPrefix(raw, []byte{0xFE, 0xFF}) {
		dec := unicode.UTF16(unicode.BigEndian, unicode.ExpectBOM).NewDecoder()
		decoded, err := decodeWithTransformer(raw, dec)
		if err != nil {
			return "", "", fmt.Errorf("subtitles: decode utf-16be bom: %w", err)
		}
		return normalizeLineEndings(strings.TrimPrefix(decoded, "\uFEFF")), "utf-16be", nil
	}

	if utf8.Valid(raw) {
		return normalizeLineEndings(strings.TrimPrefix(string(raw), "\uFEFF")), "utf-8", nil
	}

	decoded, err := decodeWithTransformer(raw, charmap.Windows1251.NewDecoder())
	if err != nil {
		return "", "", fmt.Errorf("subtitles: fallback windows-1251: %w", err)
	}
	return normalizeLineEndings(decoded), "windows-1251", nil
}

func decodeWithTransformer(raw []byte, t transform.Transformer) (string, error) {
	out, _, err := transform.Bytes(t, raw)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func normalizeLineEndings(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s
}
