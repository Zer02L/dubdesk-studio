package api

import (
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	reDASHNumberFmt  = regexp.MustCompile(`\$Number(?:%0(\d+)d)?\$`)
	reDASHTimeFmt    = regexp.MustCompile(`\$Time(?:%0(\d+)d)?\$`)
	reISODurationSec = regexp.MustCompile(`^PT(?:(\d+)H)?(?:(\d+)M)?(?:(\d+(?:\.\d+)?)S)?$`)
)

func isDASHManifest(contentType, finalPath, origPath string) bool {
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "dash+xml") {
		return true
	}
	return strings.HasSuffix(strings.ToLower(finalPath), ".mpd") ||
		strings.HasSuffix(strings.ToLower(origPath), ".mpd")
}

type mpdSegmentTimelineS struct {
	T *int64 `xml:"t,attr"`
	D int64  `xml:"d,attr"`
	R int    `xml:"r,attr"`
}

type mpdSegmentTemplate struct {
	Timescale       int64  `xml:"timescale,attr"`
	Duration        int64  `xml:"duration,attr"`
	StartNumber     int    `xml:"startNumber,attr"`
	Initialization  string `xml:"initialization,attr"`
	Media           string `xml:"media,attr"`
	SegmentTimeline *struct {
		S []mpdSegmentTimelineS `xml:"S"`
	} `xml:"SegmentTimeline"`
}

type mpdRepresentation struct {
	ID              string              `xml:"id,attr"`
	Bandwidth       int64               `xml:"bandwidth,attr"`
	Width           int                 `xml:"width,attr"`
	Height          int                 `xml:"height,attr"`
	Codecs          string              `xml:"codecs,attr"`
	MimeType        string              `xml:"mimeType,attr"`
	BaseURL         string              `xml:"BaseURL"`
	SegmentTemplate *mpdSegmentTemplate `xml:"SegmentTemplate"`
}

type mpdAdaptationSet struct {
	ContentType     string              `xml:"contentType,attr"`
	MimeType        string              `xml:"mimeType,attr"`
	Lang            string              `xml:"lang,attr"`
	BaseURL         string              `xml:"BaseURL"`
	SegmentTemplate *mpdSegmentTemplate `xml:"SegmentTemplate"`
	Representations []mpdRepresentation `xml:"Representation"`
}

type mpdPeriod struct {
	BaseURL        string             `xml:"BaseURL"`
	AdaptationSets []mpdAdaptationSet `xml:"AdaptationSet"`
}

type mpdDocument struct {
	MediaPresentationDuration string      `xml:"mediaPresentationDuration,attr"`
	BaseURL                   string      `xml:"BaseURL"`
	Periods                   []mpdPeriod `xml:"Period"`
}

func parseISODurationSeconds(raw string) float64 {
	m := reISODurationSec.FindStringSubmatch(strings.TrimSpace(raw))
	if len(m) == 0 {
		return 0
	}
	var total float64
	if m[1] != "" {
		h, _ := strconv.ParseFloat(m[1], 64)
		total += h * 3600
	}
	if m[2] != "" {
		minVal, _ := strconv.ParseFloat(m[2], 64)
		total += minVal * 60
	}
	if m[3] != "" {
		s, _ := strconv.ParseFloat(m[3], 64)
		total += s
	}
	return total
}

func mergeSegmentTemplates(parent, child *mpdSegmentTemplate) *mpdSegmentTemplate {
	if parent == nil && child == nil {
		return nil
	}
	merged := mpdSegmentTemplate{}
	if parent != nil {
		merged = *parent
	}
	if child != nil {
		if child.Timescale > 0 {
			merged.Timescale = child.Timescale
		}
		if child.Duration > 0 {
			merged.Duration = child.Duration
		}
		if child.StartNumber > 0 {
			merged.StartNumber = child.StartNumber
		}
		if child.Initialization != "" {
			merged.Initialization = child.Initialization
		}
		if child.Media != "" {
			merged.Media = child.Media
		}
		if child.SegmentTimeline != nil {
			merged.SegmentTimeline = child.SegmentTimeline
		}
	}
	if merged.Timescale <= 0 {
		merged.Timescale = 1
	}
	if merged.StartNumber <= 0 {
		merged.StartNumber = 1
	}
	return &merged
}

func resolveRelativeBaseURL(base *url.URL, raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return base, nil
	}
	ref, err := url.Parse(trimmed)
	if err != nil {
		return nil, err
	}
	return base.ResolveReference(ref), nil
}

func expandDASHTemplate(tmpl, repID string, bandwidth int64, number int, segTime int64) string {
	out := strings.ReplaceAll(tmpl, "$RepresentationID$", repID)
	out = strings.ReplaceAll(out, "$Bandwidth$", strconv.FormatInt(bandwidth, 10))
	out = reDASHNumberFmt.ReplaceAllStringFunc(out, func(m string) string {
		sub := reDASHNumberFmt.FindStringSubmatch(m)
		if len(sub) > 1 && sub[1] != "" {
			width, _ := strconv.Atoi(sub[1])
			return fmt.Sprintf("%0*d", width, number)
		}
		return strconv.Itoa(number)
	})
	out = reDASHTimeFmt.ReplaceAllStringFunc(out, func(m string) string {
		sub := reDASHTimeFmt.FindStringSubmatch(m)
		if len(sub) > 1 && sub[1] != "" {
			width, _ := strconv.Atoi(sub[1])
			return fmt.Sprintf("%0*d", width, segTime)
		}
		return strconv.FormatInt(segTime, 10)
	})
	return out
}

func buildDASHMediaPlaylist(repBase *url.URL, rep mpdRepresentation, tmpl *mpdSegmentTemplate, totalDurSec float64) ([]byte, error) {
	if tmpl == nil || tmpl.Media == "" {
		return nil, errors.New("DASH representation missing SegmentTemplate media")
	}

	resolveAndProxy := func(rel string) (string, error) {
		ref, err := url.Parse(strings.TrimSpace(rel))
		if err != nil {
			return "", err
		}
		abs := repBase.ResolveReference(ref)
		validated, verr := validateAllowedMediaURL(abs.String())
		if verr != nil {
			return "", verr
		}
		return "/api/proxy/media?mode=stream&url=" + url.QueryEscape(validated.String()), nil
	}

	var initProxied string
	if tmpl.Initialization != "" {
		initRel := expandDASHTemplate(tmpl.Initialization, rep.ID, rep.Bandwidth, tmpl.StartNumber, 0)
		var err error
		initProxied, err = resolveAndProxy(initRel)
		if err != nil {
			return nil, err
		}
	}

	type segEntry struct {
		proxiedURL string
		durSec     float64
	}
	var segments []segEntry
	maxDurSec := 1.0
	curNum := tmpl.StartNumber
	var curTime int64

	if tmpl.SegmentTimeline != nil && len(tmpl.SegmentTimeline.S) > 0 {
		for _, s := range tmpl.SegmentTimeline.S {
			if s.T != nil {
				curTime = *s.T
			}
			if s.D <= 0 {
				continue
			}
			repeat := 1
			if s.R > 0 {
				repeat += s.R
			}
			durSec := float64(s.D) / float64(tmpl.Timescale)
			if durSec > maxDurSec {
				maxDurSec = durSec
			}
			for k := 0; k < repeat; k++ {
				if len(segments) >= 10000 {
					break
				}
				rel := expandDASHTemplate(tmpl.Media, rep.ID, rep.Bandwidth, curNum, curTime)
				proxied, err := resolveAndProxy(rel)
				if err != nil {
					return nil, err
				}
				segments = append(segments, segEntry{proxiedURL: proxied, durSec: durSec})
				curNum++
				curTime += s.D
			}
			if len(segments) >= 10000 {
				break
			}
		}
	} else if tmpl.Duration > 0 && totalDurSec > 0 {
		segDur := float64(tmpl.Duration) / float64(tmpl.Timescale)
		if segDur > 0 {
			maxDurSec = segDur
			count := min(10000, int(math.Ceil(totalDurSec/segDur)))
			for k := 0; k < count; k++ {
				dur := segDur
				if k == count-1 {
					rem := totalDurSec - float64(k)*segDur
					if rem > 0.01 && rem < segDur {
						dur = rem
					}
				}
				rel := expandDASHTemplate(tmpl.Media, rep.ID, rep.Bandwidth, curNum, curTime)
				proxied, err := resolveAndProxy(rel)
				if err != nil {
					return nil, err
				}
				segments = append(segments, segEntry{proxiedURL: proxied, durSec: dur})
				curNum++
				curTime += tmpl.Duration
			}
		}
	}
	if len(segments) == 0 {
		return nil, errors.New("DASH representation produced zero segments")
	}

	targetDur := max(1, int(math.Ceil(maxDurSec)))
	var out strings.Builder
	out.Grow(len(segments) * 96)
	fmt.Fprintf(&out, "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:%d\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-MEDIA-SEQUENCE:%d\n",
		targetDur, tmpl.StartNumber)
	if initProxied != "" {
		fmt.Fprintf(&out, "#EXT-X-MAP:URI=\"%s\"\n", initProxied)
	}
	for _, seg := range segments {
		fmt.Fprintf(&out, "#EXTINF:%s,\n%s\n", strconv.FormatFloat(seg.durSec, 'f', 6, 64), seg.proxiedURL)
	}
	out.WriteString("#EXT-X-ENDLIST\n")
	return []byte(out.String()), nil
}

func convertDASHToHLS(body []byte, baseURL *url.URL, track string) ([]byte, error) {
	return convertDASHToHLSRep(body, baseURL, track, "")
}

func convertDASHToHLSRep(body []byte, baseURL *url.URL, track, repID string) ([]byte, error) {
	if baseURL == nil {
		return nil, errors.New("missing base URL for DASH manifest")
	}
	var mpd mpdDocument
	if err := xml.Unmarshal(body, &mpd); err != nil {
		return nil, err
	}
	if len(mpd.Periods) == 0 {
		return nil, errors.New("DASH manifest has no Period elements")
	}

	mpdBase, err := resolveRelativeBaseURL(baseURL, mpd.BaseURL)
	if err != nil {
		return nil, err
	}
	totalDurSec := parseISODurationSeconds(mpd.MediaPresentationDuration)

	type selectedRep struct {
		rep      mpdRepresentation
		tmpl     *mpdSegmentTemplate
		repBase  *url.URL
		effH     int
		lang     string
		mimeType string
	}

	var videoReps []selectedRep
	var audioReps []selectedRep
	for _, period := range mpd.Periods {
		pBase, perr := resolveRelativeBaseURL(mpdBase, period.BaseURL)
		if perr != nil {
			return nil, perr
		}
		for _, as := range period.AdaptationSets {
			asBase, aerr := resolveRelativeBaseURL(pBase, as.BaseURL)
			if aerr != nil {
				return nil, aerr
			}
			ct := strings.ToLower(strings.TrimSpace(as.ContentType))
			asMime := strings.ToLower(strings.TrimSpace(as.MimeType))
			for _, rep := range as.Representations {
				rBase, rerr := resolveRelativeBaseURL(asBase, rep.BaseURL)
				if rerr != nil {
					return nil, rerr
				}
				repMime := strings.ToLower(strings.TrimSpace(rep.MimeType))
				if repMime == "" {
					repMime = asMime
				}
				tmpl := mergeSegmentTemplates(as.SegmentTemplate, rep.SegmentTemplate)
				if tmpl == nil {
					continue
				}
				isVideo := ct == "video" || strings.HasPrefix(repMime, "video/")
				isAudio := ct == "audio" || strings.HasPrefix(repMime, "audio/")
				switch {
				case isVideo:
					videoReps = append(videoReps, selectedRep{
						rep:      rep,
						tmpl:     tmpl,
						repBase:  rBase,
						effH:     effectiveProxyResolutionHeight(rep.Width, rep.Height),
						mimeType: repMime,
					})
				case isAudio:
					audioReps = append(audioReps, selectedRep{
						rep:      rep,
						tmpl:     tmpl,
						repBase:  rBase,
						lang:     strings.ToLower(strings.TrimSpace(as.Lang)),
						mimeType: repMime,
					})
				}
			}
		}
	}

	if len(videoReps) == 0 {
		return nil, errors.New("DASH manifest contains no video representation")
	}

	minH := 0
	has480Plus := false
	for _, vr := range videoReps {
		if vr.effH >= 480 {
			has480Plus = true
			break
		}
	}
	if has480Plus {
		minH = 480
	} else {
		// Reject purely <480p manifests when dimensions are explicit.
		allExplicitSub480 := true
		for _, vr := range videoReps {
			if vr.effH == 0 {
				allExplicitSub480 = false
				break
			}
		}
		if allExplicitSub480 {
			return nil, errors.New("DASH manifest has only <480p video representations")
		}
	}

	filteredVideos := make([]selectedRep, 0, len(videoReps))
	for _, vr := range videoReps {
		if vr.effH > 0 && vr.effH < minH {
			continue
		}
		filteredVideos = append(filteredVideos, vr)
	}
	sort.SliceStable(filteredVideos, func(i, j int) bool {
		if filteredVideos[i].effH != filteredVideos[j].effH {
			return filteredVideos[i].effH > filteredVideos[j].effH
		}
		return filteredVideos[i].rep.Bandwidth > filteredVideos[j].rep.Bandwidth
	})
	dedupedVideos := make([]selectedRep, 0, len(filteredVideos))
	seenHeights := make(map[int]struct{}, len(filteredVideos))
	for _, vr := range filteredVideos {
		if vr.effH > 0 {
			if _, exists := seenHeights[vr.effH]; exists {
				continue
			}
			seenHeights[vr.effH] = struct{}{}
		}
		dedupedVideos = append(dedupedVideos, vr)
	}
	if len(dedupedVideos) == 0 {
		return nil, errors.New("DASH manifest contains no usable video representation")
	}

	var bestAudio *selectedRep
	if len(audioReps) > 0 {
		sort.SliceStable(audioReps, func(i, j int) bool {
			jpI := audioReps[i].lang == "jpn" || audioReps[i].lang == "ja"
			jpJ := audioReps[j].lang == "jpn" || audioReps[j].lang == "ja"
			if jpI != jpJ {
				return jpI
			}
			return audioReps[i].rep.Bandwidth > audioReps[j].rep.Bandwidth
		})
		bestAudio = &audioReps[0]
	}

	switch track {
	case "video":
		chosen := dedupedVideos[0]
		if repID != "" {
			for _, vr := range dedupedVideos {
				if vr.rep.ID == repID {
					chosen = vr
					break
				}
			}
		}
		return buildDASHMediaPlaylist(chosen.repBase, chosen.rep, chosen.tmpl, totalDurSec)
	case "audio":
		if bestAudio == nil {
			return nil, errors.New("DASH manifest contains no audio representation")
		}
		return buildDASHMediaPlaylist(bestAudio.repBase, bestAudio.rep, bestAudio.tmpl, totalDurSec)
	}

	// Validate segments in the master request too so disallowed segment hosts fail fast.
	for _, vr := range dedupedVideos {
		if _, err := buildDASHMediaPlaylist(vr.repBase, vr.rep, vr.tmpl, totalDurSec); err != nil {
			return nil, err
		}
	}
	if bestAudio != nil {
		if _, err := buildDASHMediaPlaylist(bestAudio.repBase, bestAudio.rep, bestAudio.tmpl, totalDurSec); err != nil {
			return nil, err
		}
	}

	escapedMPD := url.QueryEscape(baseURL.String())
	var out strings.Builder
	out.WriteString("#EXTM3U\n#EXT-X-VERSION:7\n")
	if bestAudio != nil {
		fmt.Fprintf(&out, `#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="aud",NAME="Original",DEFAULT=YES,AUTOSELECT=YES,URI="/api/proxy/media?mode=stream&track=audio&url=%s"`+"\n", escapedMPD)
	}
	for _, vr := range dedupedVideos {
		bw := vr.rep.Bandwidth
		if bw <= 0 {
			bw = 1500000
		}
		var codecs []string
		if vr.rep.Codecs != "" {
			codecs = append(codecs, vr.rep.Codecs)
		}
		if bestAudio != nil {
			bw += bestAudio.rep.Bandwidth
			if bestAudio.rep.Codecs != "" {
				codecs = append(codecs, bestAudio.rep.Codecs)
			}
		}
		fmt.Fprintf(&out, "#EXT-X-STREAM-INF:BANDWIDTH=%d", bw)
		if vr.rep.Width > 0 && vr.rep.Height > 0 {
			fmt.Fprintf(&out, ",RESOLUTION=%dx%d", vr.rep.Width, vr.rep.Height)
		}
		if len(codecs) > 0 {
			fmt.Fprintf(&out, `,CODECS="%s"`, strings.Join(codecs, ","))
		}
		if bestAudio != nil {
			out.WriteString(`,AUDIO="aud"`)
		}
		out.WriteByte('\n')
		if vr.rep.ID != "" {
			fmt.Fprintf(&out, "/api/proxy/media?mode=stream&track=video&rep=%s&url=%s\n", url.QueryEscape(vr.rep.ID), escapedMPD)
		} else {
			fmt.Fprintf(&out, "/api/proxy/media?mode=stream&track=video&url=%s\n", escapedMPD)
		}
	}
	return []byte(out.String()), nil
}
