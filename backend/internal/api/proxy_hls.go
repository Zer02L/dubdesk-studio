package api

import (
	"bufio"
	"bytes"
	"errors"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	reHLSAttrURI    = regexp.MustCompile(`URI="([^"]+)"`)
	reHLSResolution = regexp.MustCompile(`(?i)\bRESOLUTION=(\d+)\s*[x×]\s*(\d+)`)
	reHLSBandwidth  = regexp.MustCompile(`(?i)\bBANDWIDTH=(\d+)`)
)

func effectiveProxyResolutionHeight(width, height int) int {
	if width <= 0 && height <= 0 {
		return 0
	}
	switch {
	case height >= 2100 || width >= 3800:
		return max(height, 2160)
	case height >= 1400 || width >= 2500:
		return max(height, 1440)
	case height >= 1000 || width >= 1900:
		return max(height, 1080)
	case height >= 700 || width >= 1260:
		return max(height, 720)
	case height >= 460 || width >= 800:
		return max(height, 480)
	default:
		return height
	}
}

func isHLSPlaylist(contentType, finalPath, origPath string) bool {
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "mpegurl") {
		return true
	}
	return strings.HasSuffix(strings.ToLower(finalPath), ".m3u8") ||
		strings.HasSuffix(strings.ToLower(origPath), ".m3u8")
}

func rewriteHLSPlaylist(body []byte, baseURL *url.URL) ([]byte, error) {
	if baseURL == nil {
		return nil, errors.New("missing base URL for HLS playlist")
	}
	resolveProxy := func(rawRef string) (string, error) {
		refURL, err := url.Parse(strings.TrimSpace(rawRef))
		if err != nil {
			return "", err
		}
		abs := baseURL.ResolveReference(refURL)
		validated, verr := validateAllowedMediaURL(abs.String())
		if verr != nil {
			return "", verr
		}
		return "/api/proxy/media?mode=stream&url=" + url.QueryEscape(validated.String()), nil
	}

	type hlsVariant struct {
		infLine    string
		proxiedURI string
		effH       int
		bandwidth  int64
		origIdx    int
	}

	var headerLines []string
	var variants []hlsVariant
	pendingStreamInf := ""

	scanner := bufio.NewScanner(bytes.NewReader(body))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if pendingStreamInf == "" {
				headerLines = append(headerLines, "")
			}
			continue
		}
		if strings.HasPrefix(trimmed, "#EXT-X-STREAM-INF") {
			pendingStreamInf = line
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			var attrErr error
			rewrittenLine := reHLSAttrURI.ReplaceAllStringFunc(line, func(match string) string {
				if attrErr != nil || len(match) < 6 {
					return match
				}
				rawURI := match[5 : len(match)-1]
				proxied, err := resolveProxy(rawURI)
				if err != nil {
					attrErr = err
					return match
				}
				return `URI="` + proxied + `"`
			})
			if attrErr != nil {
				return nil, attrErr
			}
			headerLines = append(headerLines, rewrittenLine)
			continue
		}

		// Validate every URI against the SSRF allowlist before filtering variants.
		proxied, err := resolveProxy(trimmed)
		if err != nil {
			return nil, err
		}
		if pendingStreamInf != "" {
			w, h := 0, 0
			if rm := reHLSResolution.FindStringSubmatch(pendingStreamInf); len(rm) > 2 {
				w, _ = strconv.Atoi(rm[1])
				h, _ = strconv.Atoi(rm[2])
			}
			var bw int64
			if bm := reHLSBandwidth.FindStringSubmatch(pendingStreamInf); len(bm) > 1 {
				bw, _ = strconv.ParseInt(bm[1], 10, 64)
			}
			variants = append(variants, hlsVariant{
				infLine:    pendingStreamInf,
				proxiedURI: proxied,
				effH:       effectiveProxyResolutionHeight(w, h),
				bandwidth:  bw,
				origIdx:    len(variants),
			})
			pendingStreamInf = ""
			continue
		}
		headerLines = append(headerLines, proxied)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}

	var out strings.Builder
	out.Grow(len(body) + len(body)/2)
	for _, line := range headerLines {
		out.WriteString(line)
		out.WriteByte('\n')
	}

	if len(variants) > 0 {
		minH := 0
		has720 := false
		has480 := false
		for _, v := range variants {
			if v.effH >= 720 {
				has720 = true
				break
			}
			if v.effH >= 480 {
				has480 = true
			}
		}
		if has720 {
			minH = 720
		} else if has480 {
			minH = 480
		}

		kept := make([]hlsVariant, 0, len(variants))
		for _, v := range variants {
			if v.effH > 0 && v.effH < minH {
				continue
			}
			kept = append(kept, v)
		}
		sort.SliceStable(kept, func(i, j int) bool {
			if kept[i].effH != kept[j].effH {
				return kept[i].effH > kept[j].effH
			}
			if kept[i].bandwidth != kept[j].bandwidth {
				return kept[i].bandwidth > kept[j].bandwidth
			}
			return kept[i].origIdx < kept[j].origIdx
		})
		for _, v := range kept {
			out.WriteString(v.infLine)
			out.WriteByte('\n')
			out.WriteString(v.proxiedURI)
			out.WriteByte('\n')
		}
	}

	return []byte(out.String()), nil
}
