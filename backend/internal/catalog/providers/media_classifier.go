package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

var (
	reNSFWBlock = regexp.MustCompile(`(?i)\b(?:hentai|porn|nsfw|xxx|futa|sweetie\s*fox|jav|ecchi|uncensored|18\+|nude|sex|rule34|boobs)\b`)
	reNonEpClip = regexp.MustCompile(`(?i)\b(?:trailer|pv|amv|ost|soundtrack|opening|ending|op\s*\d*|ed\s*\d*|review|reaction|teaser|shorts|tiktok|edit|podcast|music\s*video|cover|parody|abridged|recap|explained|mad|gameplay|game\s*play|video\s*game|playthrough|walkthrough|let'?s\s*play|compilation|colossal\s*cut|pre-?release|bgm|yay[ıi]n\s*tekrar[ıi]|tv\s*drama|j-?drama|dorama|live\s*action|the\s*stage|stage\s*play|musical|watch\s*party|youtube|theme|1\s*hour|10\s*hours|namaste|tutorial|course|lesson|interview|making\s*of|behind\s*the\s*scenes|audiobook|full\s*ost|score)\b`)

	reEraiTag      = regexp.MustCompile(`(?i)erai[-\s]?raws?`)
	reRawMarker    = regexp.MustCompile(`(?i)\b(?:raw|raws|ohys[-\s]?raws|leopard[-\s]?raws|nc[-\s]?raws|varyg|no\s*subs?|without\s*subs?|clean\s*video|bdrip|blu-?ray)\b|без\s*субтитр`)
	reSoftsubGroup = regexp.MustCompile(`(?i)\b(?:subsplease|erai[-\s]?raws|toonshub|judas|asw|ember|horriblesubs|varyg|msubs|multi[-\s]?sub|dual[-\s]?audio|web-?dl|bdrip|cr\b)\b`)

	reRusSub           = regexp.MustCompile(`(?i)\b(?:rus\s*sub|ru\s*sub|sub\s*rus?|russian\s*sub)\b|rus\s*суб|рус\.?\s*суб|русские\s*субтитр|субтитры\s*рус|с\s*русскими\s*субтитр|суб\s*рус`)
	reEngSub           = regexp.MustCompile(`(?i)\b(?:eng\s*sub|en\s*sub|english\s*sub|sub\s*eng|subbed|subsplease|erai[-\s]?raws|horriblesubs|crunchyroll|fansub|subtitles?)\b|(?:[\[(_\-\s]sub[\])_\-\s.]|\bsub$)`)
	reOtherLangSub     = regexp.MustCompile(`(?i)\b(?:viet\s*sub|vietsub|sub\s*indo|subindo|legendado|sub\s*esp|sub\s*español|sub\s*espanol|sub\s*fr|vostfr|ger\s*sub|sub\s*ita|arab\s*sub|türkçe|turkish|bölüm|tập|tap\s*\d+)\b`)
	reForeignDubMarker = regexp.MustCompile(`(?i)(?:[.\-_ \[(](?:cast|lat|latino|castellano|spa|esp|por|ptbr|pt-br|dublado|dubbed|dub|vf|vff|fr|ger|deu|ita|hin|hindi|tamil|telugu|bengali|rus|ru|anilibria|anidub|shiza|studioband|eng\s*dub|english\s*dub|español|espanol|portugues|português|gratis|completa|subtitulada|lostfilm|novafilm|alexfilm|jaskier)[.\-_ \])]|(?:^|\b)(?:dublado|dubbed|latino|castellano|español|hindi\s*dub|tamil\s*dub|english\s*dub|rus\s*dub|anilibria|anidub|online\s*gratis|lostfilm|novafilm|alexfilm|jaskier)(?:\b|$)|кубик\s*в\s*кубе|озвучк|дубляж|анилибри|анимаунт)`)
	reDualAudio        = regexp.MustCompile(`(?i)\bdual[-\s]?audio\b`)

	reWrongSeasonS1A = regexp.MustCompile(`(?i)\b(?:s|t|season|temporada|sezon|phan|phần|part)\s*0?[2-9]\b`)
	reWrongSeasonS1B = regexp.MustCompile(`(?i)\b(?:2nd|3rd|4th|5th)\s*season\b|\bs0?[2-9]e\d+|\b2x\d+|\b[2-9]\s*сезон\b`)
	reSeasonExtractA = regexp.MustCompile(`(?i)\b(?:s|season|temporada|sezon)\s*0?(\d+)\b`)
	reSeasonExtractB = regexp.MustCompile(`(?i)\b(\d+)\s*сезон\b`)

	reHashTag         = regexp.MustCompile(`(?i)\[[0-9a-f]{8}\]`)
	reYearTag         = regexp.MustCompile(`\b(?:19\d{2}|20\d{2})\b`)
	reTechTokens      = regexp.MustCompile(`(?i)\b(?:2160p|1080p|720p|576p|480p|360p|x264|x265|h\.?264|h\.?265|hevc|av1|10bit|8bit|5\.1|2\.0|60fps|24fps|crf\s*\d+|aac\s*2\.0|ddp\s*5\.1|track\s*\d+)\b`)
	reEpRange         = regexp.MustCompile(`\b0?\d+\s*[-–—]\s*0?\d+\b`)
	reAnyExplicit     = regexp.MustCompile(`(?i)(?:s\d{1,2}[\s._\-]*e(\d{1,3})|\d+x(\d{1,3})|\bep\.?[\s._\-]*(\d{1,3})|\bepisode[\s._\-]*(\d{1,3})|серия[\s._\-]*(\d{1,3})|第\s*(\d{1,3})\s*話)`)
	reSeasonPrefix    = regexp.MustCompile(`(?i)(?:^|[\s._\-\[(])(?:s|season|sezon|part)[\s._\-]*0?\d+($|[\s._\-\])])`)
	reBracketBlock    = regexp.MustCompile(`\[[^\]]*\]`)
	reParenBlock      = regexp.MustCompile(`\([^)]*\)`)
	reMediaFileExt    = regexp.MustCompile(`(?i)\.(?:mkv|mp4|avi|ts|mov|webm|m4v|ass|ssa|srt|vtt|sub)$`)
	reReleaseEpCut    = regexp.MustCompile(`(?i)(?:\bs\d{1,2}\s*e\d{1,4}|\b\d{1,2}x\d{1,4}|\b\d{1,3}\s*[~–-]\s*\d{1,3}\b|\s[-–]\s*\d{1,4}(?:\s|v\d|$)|\b(?:ep|episode|e)\s*\.?\s*\d{1,4}|\bсерия\s*\d{1,4}|\b\d{1,4}\s*серия|\bs\d{1,2}\b|\bseason\s*\d{1,2}\b|\b\d{1,2}\s*сезон\b)`)
	reDigitsOnlyToken = regexp.MustCompile(`^\d+$`)
	reIMDbToken       = regexp.MustCompile(`^tt\d+$`)

	reJapaneseChars = regexp.MustCompile(`[ぁ-んァ-ヶ一-龯]`)
	reRawWords      = regexp.MustCompile(`(?i)\b(?:raw|raws|jpn|japanese)\b`)
	rePlayerJSUrl   = regexp.MustCompile(`(?i)(?:\[(\d{3,4}p)\])?(https://[^\s"',<>]+?\.mp4/?(?:\?[^\s"',<>]*)?)`)
	reCrunchyroll   = regexp.MustCompile(`(?i)\b(?:crunchyroll|subsplease|erai[-\s]?raws|cr\s*web-?dl)\b`)
	reQualityDim    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(\d{3,4})\s*[x×]\s*(\d{3,4})(?:$|[^a-z0-9])`)
	reQualityP      = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(2160|1440|1080|720|576|540|480|476|360|240|144)p(?:$|[^a-z0-9])`)
	reQuality4K     = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:4k|uhd)(?:$|[^a-z0-9])`)
	reQuality2K     = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:2k|qhd)(?:$|[^a-z0-9])`)
	reQualityFHD    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:full\s*hd|fhd)(?:$|[^a-z0-9])`)
)

var nonJPSubDubLangs = map[string]struct{}{
	"eng": {}, "en": {}, "spa": {}, "es": {}, "por": {}, "pt": {}, "rus": {}, "ru": {},
	"fra": {}, "fr": {}, "deu": {}, "de": {}, "ita": {}, "it": {}, "hin": {}, "hi": {},
	"tur": {}, "tr": {}, "tam": {}, "tel": {}, "ben": {},
}

var foreignSubLangs = map[string]struct{}{
	"spa": {}, "es": {}, "por": {}, "pt": {}, "vie": {}, "vi": {}, "ind": {}, "id": {},
	"fra": {}, "fr": {}, "deu": {}, "de": {}, "ita": {}, "it": {}, "ara": {}, "ar": {},
	"tur": {}, "tr": {}, "chi": {}, "zho": {}, "kor": {}, "pol": {}, "pl": {}, "tha": {},
}

// MediaProbeInfo holds container/codec/language metadata reported by ffprobe.
type MediaProbeInfo struct {
	VideoCodecs      []string
	AudioCodecs      []string
	AudioLangs       []string
	SubtitleLangs    []string
	Width            int
	Height           int
	HasPlayableVideo bool
	IsBrowserH264    bool
	IsBrowserAudio   bool
}

// HasRawNoSubMarker checks whether a title/filename explicitly indicates clean RAW / no-subtitles without matching "Erai-raws".
func HasRawNoSubMarker(text string) bool {
	cleaned := reEraiTag.ReplaceAllString(text, " ")
	return reRawMarker.MatchString(cleaned)
}

func HasForeignDubMarker(text string) bool {
	withoutSub := reRusSub.ReplaceAllString(text, " ")
	withoutSub = reEngSub.ReplaceAllString(withoutSub, " ")
	withoutSub = reDualAudio.ReplaceAllString(withoutSub, " ")
	return reForeignDubMarker.MatchString(withoutSub)
}

func HasWrongSeasonMarker(text string, expectedSeason int) bool {
	lower := strings.ToLower(text)
	if expectedSeason <= 1 {
		return reWrongSeasonS1A.MatchString(lower) || reWrongSeasonS1B.MatchString(lower)
	}
	if m := reSeasonExtractA.FindStringSubmatch(lower); len(m) > 1 {
		if n, err := strconv.Atoi(m[1]); err == nil && n != expectedSeason {
			return true
		}
	}
	if m := reSeasonExtractB.FindStringSubmatch(lower); len(m) > 1 {
		if n, err := strconv.Atoi(m[1]); err == nil && n != expectedSeason {
			return true
		}
	}
	return false
}

var releaseTitleStopwords = map[string]struct{}{
	"the": {}, "a": {}, "an": {}, "of": {}, "in": {}, "to": {}, "no": {}, "wa": {}, "ga": {}, "wo": {}, "and": {},
	"в": {}, "и": {}, "на": {}, "по": {}, "с": {}, "к": {},
	"tv": {}, "raw": {}, "raws": {}, "batch": {}, "complete": {}, "sub": {}, "subs": {}, "subbed": {}, "dub": {}, "dubbed": {},
	"dual": {}, "audio": {}, "multi": {}, "multisub": {}, "multi2": {}, "uncensored": {}, "bd": {}, "bdrip": {}, "bluray": {},
	"web": {}, "webdl": {}, "webrip": {}, "nf": {}, "cr": {}, "mkv": {}, "mp4": {}, "season": {}, "сезон": {},
	"h264": {}, "h265": {}, "x264": {}, "x265": {}, "hevc": {}, "avc": {}, "av1": {}, "aac": {}, "eac3": {}, "ac3": {},
	"dts": {}, "flac": {}, "ddp": {}, "10bit": {}, "8bit": {}, "hd": {}, "fhd": {}, "uhd": {}, "4k": {},
	"repack": {}, "proper": {}, "remux": {}, "vostfr": {}, "rus": {}, "eng": {}, "jpn": {}, "ru": {}, "en": {}, "jp": {}, "ja": {},
	"subtitles": {}, "субтитры": {}, "оригинал": {}, "fsg": {}, "anilibria": {}, "aniliberty": {}, "subsplease": {},
	"erai": {}, "crunchyroll": {}, "wakanim": {}, "netflix": {}, "anime365": {}, "anisub": {}, "opensubtitles": {},
	"v1": {}, "v2": {}, "v3": {}, "v4": {}, "page1": {}, "part": {},
}

// ExtractReleaseTitlePortion strips release group tags, brackets, file extensions, tech tokens,
// and truncates at the first episode/season indicator to isolate the work title.
func ExtractReleaseTitlePortion(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = reMediaFileExt.ReplaceAllString(s, "")
	s = reBracketBlock.ReplaceAllString(s, " ")
	s = reParenBlock.ReplaceAllString(s, " ")
	s = strings.NewReplacer(".", " ", "_", " ").Replace(s)
	s = reYearTag.ReplaceAllString(s, " ")
	s = reTechTokens.ReplaceAllString(s, " ")
	s = strings.Join(strings.Fields(s), " ")
	if loc := reReleaseEpCut.FindStringIndex(s); loc != nil {
		s = strings.TrimSpace(s[:loc[0]])
	}
	return strings.Trim(s, " -–—:|/")
}

func isLatinOrCyrillicWord(tok string) (isLat bool, isCyr bool) {
	for _, r := range tok {
		switch {
		case r >= 'a' && r <= 'z':
			isLat = true
		case r >= 'а' && r <= 'я' || r == 'ё':
			isCyr = true
		}
	}
	return isLat, isCyr
}

// HasUnexpectedSequelWords returns true when candidateTitle matches a target title but
// contains extra sequel/spin-off words (e.g. "Horimiya - Piece" when searching "Horimiya").
func HasUnexpectedSequelWords(candidateTitle string, targetTitles []string) bool {
	if len(targetTitles) == 0 {
		return false
	}
	titlePart := ExtractReleaseTitlePortion(candidateTitle)
	if titlePart == "" {
		return false
	}
	candNorm := catalog.NormalizeTitle(titlePart)
	if candNorm == "" {
		return false
	}

	targetTokens := make(map[string]struct{})
	hasLatTarget, hasCyrTarget := false, false
	for _, t := range targetTitles {
		normT := catalog.NormalizeTitle(t)
		for _, w := range strings.Fields(normT) {
			if len([]rune(w)) < 2 {
				continue
			}
			if _, stop := releaseTitleStopwords[w]; stop {
				continue
			}
			targetTokens[w] = struct{}{}
			l, c := isLatinOrCyrillicWord(w)
			if l {
				hasLatTarget = true
			}
			if c {
				hasCyrTarget = true
			}
		}
	}
	if len(targetTokens) == 0 {
		return false
	}

	matched := 0
	unexpected := 0
	for _, w := range strings.Fields(candNorm) {
		if len([]rune(w)) < 2 || reDigitsOnlyToken.MatchString(w) || reIMDbToken.MatchString(w) {
			continue
		}
		if _, stop := releaseTitleStopwords[w]; stop {
			continue
		}
		l, c := isLatinOrCyrillicWord(w)
		if !l && !c {
			continue
		}
		// Skip words in a script not represented in targetTitles (e.g. Russian release prefix for English target).
		if (l && !c && !hasLatTarget) || (c && !l && !hasCyrTarget) {
			continue
		}
		if _, ok := targetTokens[w]; ok {
			matched++
			continue
		}
		// Allow plural/possessive stems of length >= 4 (e.g. "journeys" vs "journey").
		stemMatch := false
		if len([]rune(w)) >= 4 {
			for tt := range targetTokens {
				if len([]rune(tt)) >= 4 && (strings.HasPrefix(w, tt) || strings.HasPrefix(tt, w)) {
					diff := len([]rune(w)) - len([]rune(tt))
					if diff >= -2 && diff <= 2 {
						stemMatch = true
						break
					}
				}
			}
		}
		if stemMatch {
			matched++
			continue
		}
		unexpected++
	}
	return matched > 0 && unexpected > 0
}

// ScoreEpisodeFilename scores how strongly a filename or video title matches an episode number.
// Implemented strictly with Go RE2 expressions (no lookarounds).
func ScoreEpisodeFilename(filename string, episode int) int {
	if episode <= 0 {
		return 0
	}
	cleaned := strings.ToLower(filename)
	cleaned = reHashTag.ReplaceAllString(cleaned, " ")
	cleaned = reYearTag.ReplaceAllString(cleaned, " ")
	cleaned = reTechTokens.ReplaceAllString(cleaned, " ")

	if reNonEpClip.MatchString(cleaned) || reNSFWBlock.MatchString(cleaned) {
		return 0
	}

	epStr := strconv.Itoa(episode)
	eExactRe := regexp.MustCompile(fmt.Sprintf(`(?:^|[^a-z0-9])e0?%s(?:$|[^\d])`, regexp.QuoteMeta(epStr)))

	if reEpRange.MatchString(cleaned) && !eExactRe.MatchString(cleaned) {
		return 0
	}

	explicitRe := regexp.MustCompile(fmt.Sprintf(
		`(?:s\d{1,2}[._\-\s]*e0?%s(?:$|[^\d])|\d+x0?%s(?:$|[^\d])|(?:^|[^a-z0-9])e0?%s(?:$|[^\d])|\bep\.?[\s._\-]*0?%s(?:$|[^\d])|\bepisode[\s._\-]*0?%s(?:$|[^\d])|\bt[aậ]p[\s._\-]*0?%s(?:$|[^\d])|серия[\s._\-]*0?%s(?:$|[^\d])|第\s*0?%s\s*話|(?:^|[^\d])0?%s\s*話|#0?%s(?:$|[^\d]))`,
		epStr, epStr, epStr, epStr, epStr, epStr, epStr, epStr, epStr, epStr,
	))
	if explicitRe.MatchString(cleaned) {
		return 100
	}

	for _, m := range reAnyExplicit.FindAllStringSubmatch(cleaned, -1) {
		for i := 1; i < len(m); i++ {
			if m[i] == "" {
				continue
			}
			if foundNum, err := strconv.Atoi(m[i]); err == nil && foundNum != episode {
				return 0
			}
		}
	}

	withoutSeason := reSeasonPrefix.ReplaceAllString(cleaned, " $1")
	padded := fmt.Sprintf("%02d", episode)
	delimRe := regexp.MustCompile(fmt.Sprintf(`(?:^|[\s_\-\[(])(?:%s|%s)(?:[\s_\-\])\.]|$)`, padded, epStr))
	if delimRe.MatchString(withoutSeason) {
		return 80
	}
	return 0
}

// ProbeMediaStreams runs ffprobe when available; returns nil immediately when ffprobePath == "".
func ProbeMediaStreams(ctx context.Context, ffprobePath, rawURL string) *MediaProbeInfo {
	if ffprobePath == "" || !strings.HasPrefix(rawURL, "https://") {
		return nil
	}
	cmd := exec.CommandContext(ctx, ffprobePath,
		"-v", "error",
		"-show_entries", "stream=index,codec_type,codec_name,width,height:stream_tags=language,title",
		"-of", "json",
		rawURL,
	)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var parsed struct {
		Streams []struct {
			CodecType string `json:"codec_type"`
			CodecName string `json:"codec_name"`
			Width     int    `json:"width"`
			Height    int    `json:"height"`
			Tags      struct {
				Language string `json:"language"`
			} `json:"tags"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return nil
	}
	var info MediaProbeInfo
	for _, st := range parsed.Streams {
		codec := strings.ToLower(st.CodecName)
		lang := strings.ToLower(st.Tags.Language)
		if lang == "" {
			lang = "und"
		}
		switch st.CodecType {
		case "video":
			if codec != "" && codec != "mjpeg" && codec != "png" {
				info.VideoCodecs = append(info.VideoCodecs, codec)
				if info.Width == 0 && info.Height == 0 && (st.Width > 0 || st.Height > 0) {
					info.Width = st.Width
					info.Height = st.Height
				}
				if codec == "h264" || codec == "vp9" || codec == "vp8" || codec == "av1" {
					info.IsBrowserH264 = true
				}
			}
		case "audio":
			info.AudioCodecs = append(info.AudioCodecs, codec)
			info.AudioLangs = append(info.AudioLangs, lang)
		case "subtitle":
			info.SubtitleLangs = append(info.SubtitleLangs, lang)
		}
	}
	info.HasPlayableVideo = len(info.VideoCodecs) > 0 && len(info.AudioLangs) > 0
	if len(info.AudioCodecs) > 0 {
		switch info.AudioCodecs[0] {
		case "aac", "opus", "mp3", "vorbis", "flac":
			info.IsBrowserAudio = true
		}
	}
	return &info
}

type AudioClassification struct {
	Allowed    bool
	AudioLang  string
	ScoreBonus int
	Badge      string
}

type SubtitleClassification struct {
	Allowed  bool
	Mode     string // "none" | "ru" | "en"
	TierRank int
	LabelTag string
}

// ClassifyAudioForAnime enforces original Japanese / clean audio filtering when probing anime sources.
func ClassifyAudioForAnime(probe *MediaProbeInfo, filename, docTitle string, docLang string) AudioClassification {
	combined := strings.ToLower(filename + " " + docTitle)
	docLangLower := strings.ToLower(docLang)
	isExplicitRuSub := reRusSub.MatchString(combined)
	isExplicitEnSub := reEngSub.MatchString(combined)
	isMkvOrSoftsub := strings.HasSuffix(strings.ToLower(filename), ".mkv") || reSoftsubGroup.MatchString(combined)

	if probe != nil && len(probe.AudioLangs) > 0 {
		hasJpn := false
		for _, l := range probe.AudioLangs {
			if l == "jpn" || l == "ja" || l == "jap" || l == "japanese" {
				hasJpn = true
				break
			}
		}
		first := probe.AudioLangs[0]
		if first == "jpn" || first == "ja" || first == "jap" {
			return AudioClassification{Allowed: true, AudioLang: "jp", ScoreBonus: 5, Badge: "Оригинал JP"}
		}
		if _, nonJP := nonJPSubDubLangs[first]; nonJP {
			if hasJpn {
				return AudioClassification{Allowed: false, AudioLang: "dual", ScoreBonus: -999}
			}
			return AudioClassification{Allowed: false, AudioLang: "unknown", ScoreBonus: -999}
		}
	}

	if HasForeignDubMarker(filename) || HasForeignDubMarker(docTitle) {
		return AudioClassification{Allowed: false, AudioLang: "unknown", ScoreBonus: -999}
	}

	if docLangLower != "" && !strings.Contains(docLangLower, "jpn") && !strings.Contains(docLangLower, "japanese") {
		if regexp.MustCompile(`\b(?:spa|por|hin|ita|fra|deu|tur)\b`).MatchString(docLangLower) ||
			(regexp.MustCompile(`\brus\b`).MatchString(docLangLower) && !isExplicitRuSub) {
			return AudioClassification{Allowed: false, AudioLang: "unknown", ScoreBonus: -999}
		}
	}

	hasJPClue := strings.Contains(docLangLower, "jpn") ||
		strings.Contains(docLangLower, "japanese") ||
		isExplicitRuSub ||
		isExplicitEnSub ||
		isMkvOrSoftsub ||
		reJapaneseChars.MatchString(combined) ||
		reRawWords.MatchString(combined)

	if hasJPClue {
		return AudioClassification{Allowed: true, AudioLang: "jp", ScoreBonus: 2, Badge: "Оригинал JP"}
	}
	return AudioClassification{Allowed: true, AudioLang: "original", ScoreBonus: 0, Badge: "Оригинал"}
}

// ClassifyVideoSubtitles classifies subtitle cleanliness across tier 1 (clean), tier 2 (RU), tier 3 (EN).
func ClassifyVideoSubtitles(probe *MediaProbeInfo, filename, docTitle string, isMkvSoftsub, isCleanIaDerivativeOfMkv bool) SubtitleClassification {
	combined := filename + " " + docTitle
	isMkv := isMkvSoftsub || strings.HasSuffix(strings.ToLower(filename), ".mkv")

	if !isMkv && !isCleanIaDerivativeOfMkv && reOtherLangSub.MatchString(combined) {
		return SubtitleClassification{Allowed: false, Mode: "none", TierRank: 999}
	}

	var subLangs []string
	if probe != nil {
		subLangs = probe.SubtitleLangs
	}

	if isMkv {
		if len(subLangs) > 0 {
			return SubtitleClassification{Allowed: true, Mode: "none", TierRank: 12, LabelTag: "Без субтитров (Softsub MKV)"}
		}
		return SubtitleClassification{Allowed: true, Mode: "none", TierRank: 10, LabelTag: "Без субтитров (RAW MKV)"}
	}
	if isCleanIaDerivativeOfMkv && len(subLangs) == 0 {
		return SubtitleClassification{Allowed: true, Mode: "none", TierRank: 11, LabelTag: "Без субтитров (Clean MP4)"}
	}

	hasRuSubStream := false
	hasEnSubStream := false
	allForeign := len(subLangs) > 0
	for _, l := range subLangs {
		if l == "rus" || l == "ru" {
			hasRuSubStream = true
			allForeign = false
		} else if l == "eng" || l == "en" {
			hasEnSubStream = true
			allForeign = false
		} else if _, isForeign := foreignSubLangs[l]; !isForeign {
			allForeign = false
		}
	}
	if allForeign && !hasRuSubStream && !hasEnSubStream {
		return SubtitleClassification{Allowed: false, Mode: "none", TierRank: 999}
	}

	isExplicitRaw := HasRawNoSubMarker(combined)
	isRuSub := reRusSub.MatchString(combined) || hasRuSubStream
	isEnSub := reEngSub.MatchString(combined) || hasEnSubStream

	if isExplicitRaw && !isRuSub && !isEnSub {
		return SubtitleClassification{Allowed: true, Mode: "none", TierRank: 10, LabelTag: "Без субтитров (RAW)"}
	}
	if isRuSub {
		return SubtitleClassification{Allowed: true, Mode: "ru", TierRank: 100, LabelTag: "RU субтитры"}
	}
	if isEnSub {
		return SubtitleClassification{Allowed: true, Mode: "en", TierRank: 200, LabelTag: "EN субтитры"}
	}
	return SubtitleClassification{Allowed: true, Mode: "none", TierRank: 18, LabelTag: "Без субтитров"}
}

// EffectiveResolutionHeight maps raw width/height across 16:9, 4:3, and cinema aspect ratios to canonical quality heights.
func EffectiveResolutionHeight(width, height int) int {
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

// ParseVideoQualityHeight extracts the highest explicit resolution height from a quality label, filename, or URL.
// Returns 0 when no explicit resolution is present (e.g. "HD", "MP4", "HLS").
func ParseVideoQualityHeight(raw string) int {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0
	}
	switch trimmed {
	case "2160":
		return 2160
	case "1440":
		return 1440
	case "1080":
		return 1080
	case "720":
		return 720
	case "576":
		return 576
	case "540":
		return 540
	case "480":
		return 480
	case "476":
		return 480
	case "360":
		return 360
	case "240":
		return 240
	case "144":
		return 144
	}

	best := 0
	for _, m := range reQualityDim.FindAllStringSubmatch(raw, -1) {
		w, errW := strconv.Atoi(m[1])
		h, errH := strconv.Atoi(m[2])
		if errW == nil && errH == nil && w >= 256 && w <= 7680 && h >= 144 && h <= 4320 {
			best = max(best, EffectiveResolutionHeight(w, h))
		}
	}
	for _, m := range reQualityP.FindAllStringSubmatch(raw, -1) {
		if p, err := strconv.Atoi(m[1]); err == nil {
			best = max(best, EffectiveResolutionHeight(0, p))
		}
	}
	if reQuality4K.MatchString(raw) {
		best = max(best, 2160)
	}
	if reQuality2K.MatchString(raw) {
		best = max(best, 1440)
	}
	if reQualityFHD.MatchString(raw) {
		best = max(best, 1080)
	}
	return best
}

// NormalizeHeightToQualityLabel formats an effective video height into a display label ("1080p", "720p", "480p", ...).
func NormalizeHeightToQualityLabel(height int) string {
	switch {
	case height >= 2100:
		return "2160p"
	case height >= 1400:
		return "1440p"
	case height >= 1000:
		return "1080p"
	case height >= 700:
		return "720p"
	case height >= 540:
		return strconv.Itoa(height) + "p"
	case height >= 460:
		return "480p"
	case height > 0:
		return strconv.Itoa(height) + "p"
	default:
		return ""
	}
}

// DetectQualityLabel infers resolution label ("1080p", "720p", "480p", "MP4") from a URL or filename.
func DetectQualityLabel(raw string) string {
	if h := ParseVideoQualityHeight(raw); h > 0 {
		return NormalizeHeightToQualityLabel(h)
	}
	return "MP4"
}

type PlayerJSQuality struct {
	Quality string
	URL     string
}

// FilterPlayerJSQualities drops <480p streams, sorts highest resolution first,
// and drops <720p fallbacks whenever at least one >=720p stream exists.
func FilterPlayerJSQualities(qualities []PlayerJSQuality) []PlayerJSQuality {
	filtered := make([]PlayerJSQuality, 0, len(qualities))
	has720Plus := false
	for _, q := range qualities {
		h := ParseVideoQualityHeight(q.Quality)
		if h == 0 {
			h = ParseVideoQualityHeight(q.URL)
		}
		if h > 0 && h < 460 {
			continue
		}
		if h >= 700 {
			has720Plus = true
		}
		filtered = append(filtered, q)
	}
	if has720Plus {
		onlyHD := make([]PlayerJSQuality, 0, len(filtered))
		for _, q := range filtered {
			h := ParseVideoQualityHeight(q.Quality)
			if h == 0 {
				h = ParseVideoQualityHeight(q.URL)
			}
			if h >= 700 {
				onlyHD = append(onlyHD, q)
			}
		}
		filtered = onlyHD
	}
	sortKey := func(q PlayerJSQuality) int {
		h := ParseVideoQualityHeight(q.Quality)
		if h == 0 {
			h = ParseVideoQualityHeight(q.URL)
		}
		if h == 0 {
			return 650 // unknown height sits after >=720p and before <720p
		}
		return h
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		return sortKey(filtered[i]) > sortKey(filtered[j])
	})
	return filtered
}

// CollectPlayerJSQualities drops <480p streams, normalizes labels, deduplicates by height,
// and returns all selectable >=480p variants sorted highest resolution first.
func CollectPlayerJSQualities(qualities []PlayerJSQuality) []PlayerJSQuality {
	type entry struct {
		q PlayerJSQuality
		h int
	}
	byHeight := make(map[int]entry, len(qualities))
	var unknown []PlayerJSQuality
	for _, q := range qualities {
		h := ParseVideoQualityHeight(q.Quality)
		if h == 0 {
			h = ParseVideoQualityHeight(q.URL)
		}
		if h > 0 && h < 460 {
			continue
		}
		if h == 0 {
			unknown = append(unknown, q)
			continue
		}
		lbl := NormalizeHeightToQualityLabel(h)
		if lbl == "" {
			lbl = q.Quality
		}
		if _, exists := byHeight[h]; !exists {
			byHeight[h] = entry{
				q: PlayerJSQuality{Quality: lbl, URL: q.URL},
				h: h,
			}
		}
	}
	entries := make([]entry, 0, len(byHeight))
	for _, e := range byHeight {
		entries = append(entries, e)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].h > entries[j].h
	})
	out := make([]PlayerJSQuality, 0, len(entries)+len(unknown))
	for _, e := range entries {
		out = append(out, e.q)
	}
	out = append(out, unknown...)
	return out
}

// ParsePlayerJSQualityUrls extracts `[720p]https://...mp4` quality mappings from PlayerJS config strings.
func ParsePlayerJSQualityUrls(rawFileSpec string) []PlayerJSQuality {
	decoded := strings.TrimSpace(strings.ReplaceAll(rawFileSpec, "&amp;", "&"))
	spec := decoded
	if idx := strings.Index(decoded, "file="); idx != -1 {
		spec = decoded[idx+5:]
		if amp := strings.IndexByte(spec, '&'); amp != -1 {
			spec = spec[:amp]
		}
	}
	matches := rePlayerJSUrl.FindAllStringSubmatch(spec, -1)
	results := make([]PlayerJSQuality, 0, len(matches))
	seen := make(map[string]struct{}, len(matches))
	for _, m := range matches {
		u := m[2]
		if u == "" {
			continue
		}
		if _, dup := seen[u]; dup {
			continue
		}
		seen[u] = struct{}{}
		q := m[1]
		if q == "" {
			q = DetectQualityLabel(u)
		}
		results = append(results, PlayerJSQuality{Quality: q, URL: u})
	}
	return results
}

type RankedVideoCandidate struct {
	Source catalog.OnlineVideoSource
	Rank   int
}

func isRussianDubVideoSource(src catalog.OnlineVideoSource) bool {
	if src.HasRussianDub {
		return true
	}
	if !src.IsOriginalAudio && (strings.EqualFold(src.Language, "ru") || strings.EqualFold(src.AudioType, "dub")) {
		return true
	}
	return false
}

func videoSourcePriority(src catalog.OnlineVideoSource) int {
	if src.IsOriginalAudio {
		switch strings.ToLower(src.SubtitleMode) {
		case "", "none":
			if !src.HasSubtitles {
				return 0
			}
			return 1
		case "ru":
			return 1
		case "en":
			return 2
		default:
			return 2
		}
	}
	return 3
}

func isYummyAnimeVideoSource(src catalog.OnlineVideoSource) bool {
	switch src.Provider {
	case "ru_yummyanime", "yummyanime_tv", "kodik_yummy":
		return true
	}
	site := strings.ToLower(strings.TrimSpace(src.SourceSite))
	return site == "ru.yummyani.me" ||
		site == "yummyani.me" ||
		strings.HasSuffix(site, ".yummyani.me") ||
		site == "yummyanime.tv" ||
		strings.HasSuffix(site, ".yummyanime.tv") ||
		site == "api.yani.tv" ||
		site == "yani.tv"
}

func videoProviderPriority(src catalog.OnlineVideoSource) int {
	switch src.Provider {
	case "ru_yummyanime", "yummyanime_tv":
		return 0
	case "kodik_yummy":
		return 1
	case "nyaa_torrserve", "anisubtv", "consumet":
		return 2
	default:
		if isYummyAnimeVideoSource(src) {
			return 0
		}
		return 3
	}
}

func sourceQualityHeight(src catalog.OnlineVideoSource) int {
	if h := ParseVideoQualityHeight(src.Quality); h > 0 {
		return h
	}
	return ParseVideoQualityHeight(src.Title)
}

func sourceQualityBucket(h int) int {
	switch {
	case h >= 2100:
		return 0
	case h >= 1000:
		return 1
	case h >= 700:
		return 2
	case h == 0:
		return 3
	default:
		return 4
	}
}

// videoSourceKey identifies the actual site behind a stream so the ranked list
// can be spread across different sources instead of being dominated by one host.
func videoSourceKey(src catalog.OnlineVideoSource) string {
	key := strings.ToLower(strings.TrimSpace(src.SourceSite))
	if key == "" {
		key = strings.ToLower(strings.TrimSpace(src.Provider))
	}
	if key == "" {
		key = "unknown"
	}
	return key
}

// interleaveBySource round-robins an already-ranked tier by source site. Bucket
// order follows each site's first (best-ranked) appearance, so the best sources
// still lead while the top of the list shows videos from different sites.
func interleaveBySource(ranked []catalog.OnlineVideoSource) []catalog.OnlineVideoSource {
	if len(ranked) <= 1 {
		return ranked
	}
	buckets := make(map[string][]catalog.OnlineVideoSource, len(ranked))
	order := make([]string, 0, len(ranked))
	for _, src := range ranked {
		key := videoSourceKey(src)
		if _, ok := buckets[key]; !ok {
			order = append(order, key)
		}
		buckets[key] = append(buckets[key], src)
	}
	out := make([]catalog.OnlineVideoSource, 0, len(ranked))
	for len(out) < len(ranked) {
		added := false
		for _, key := range order {
			if len(buckets[key]) == 0 {
				continue
			}
			out = append(out, buckets[key][0])
			buckets[key] = buckets[key][1:]
			added = true
		}
		if !added {
			break
		}
	}
	return out
}

func isSeaDexVideoSource(src catalog.OnlineVideoSource) bool {
	return strings.EqualFold(strings.TrimSpace(src.SourceSite), "seadex.moe")
}

func isCrunchyrollVideoSource(src catalog.OnlineVideoSource) bool {
	return reCrunchyroll.MatchString(src.Title) ||
		reCrunchyroll.MatchString(src.SourceLabel) ||
		reCrunchyroll.MatchString(src.SourceSite)
}

func videoRankingTier(src catalog.OnlineVideoSource) int {
	if !src.IsOriginalAudio {
		return 6
	}
	subTier := videoSourcePriority(src)
	if isYummyAnimeVideoSource(src) {
		return subTier
	}
	return 3 + subTier
}

// DedupeAndSortVideoSources filters <480p (and drops 480p whenever >=720p is available),
// deduplicates by StreamURL, orders YummyAnime original-audio streams first (ru.yummyani.me /
// yummyanime.tv -> old.yummyani.me; clean -> ru -> en) ahead of non-YummyAnime providers
// (clean -> ru -> en; nyaa.si / anisub.tv / consumet -> others), prefers >=720p and higher
// resolution before Crunchyroll tie-breakers, then interleaves each tier by source site.
func DedupeAndSortVideoSources(items []RankedVideoCandidate) []catalog.OnlineVideoSource {
	kept := make([]RankedVideoCandidate, 0, len(items))
	has720Plus := false
	for _, item := range items {
		if item.Source.StreamType == "youtube" || item.Source.StreamURL == "" || isRussianDubVideoSource(item.Source) {
			continue
		}
		h := sourceQualityHeight(item.Source)
		if h > 0 && h < 460 {
			continue
		}
		if h >= 700 {
			has720Plus = true
		}
		kept = append(kept, item)
	}
	if has720Plus {
		onlyHDOrUnknown := make([]RankedVideoCandidate, 0, len(kept))
		for _, item := range kept {
			h := sourceQualityHeight(item.Source)
			if h > 0 && h < 700 {
				continue
			}
			onlyHDOrUnknown = append(onlyHDOrUnknown, item)
		}
		kept = onlyHDOrUnknown
	}

	sort.SliceStable(kept, func(i, j int) bool {
		ti := videoRankingTier(kept[i].Source)
		tj := videoRankingTier(kept[j].Source)
		if ti != tj {
			return ti < tj
		}
		hi := sourceQualityHeight(kept[i].Source)
		hj := sourceQualityHeight(kept[j].Source)
		sub720i := hi > 0 && hi < 700
		sub720j := hj > 0 && hj < 700
		if sub720i != sub720j {
			return !sub720i
		}
		vi := videoProviderPriority(kept[i].Source)
		vj := videoProviderPriority(kept[j].Source)
		if vi != vj {
			return vi < vj
		}
		sdi := isSeaDexVideoSource(kept[i].Source)
		sdj := isSeaDexVideoSource(kept[j].Source)
		if sdi != sdj {
			return sdi
		}
		bi := sourceQualityBucket(hi)
		bj := sourceQualityBucket(hj)
		if bi != bj {
			return bi < bj
		}
		ci := isCrunchyrollVideoSource(kept[i].Source)
		cj := isCrunchyrollVideoSource(kept[j].Source)
		if ci != cj {
			return ci
		}
		if kept[i].Rank != kept[j].Rank {
			return kept[i].Rank < kept[j].Rank
		}
		return kept[i].Source.Score > kept[j].Source.Score
	})
	ranked := make([]catalog.OnlineVideoSource, 0, len(kept))
	seen := make(map[string]struct{}, len(kept))
	for _, item := range kept {
		if _, ok := seen[item.Source.StreamURL]; ok {
			continue
		}
		seen[item.Source.StreamURL] = struct{}{}
		src := item.Source
		if src.Score == 0 {
			src.Score = max(1, 300-item.Rank)
		}
		ranked = append(ranked, src)
	}

	tiers := make(map[int][]catalog.OnlineVideoSource, 7)
	var tierOrder []int
	for _, src := range ranked {
		tier := videoRankingTier(src)
		if _, ok := tiers[tier]; !ok {
			tierOrder = append(tierOrder, tier)
		}
		tiers[tier] = append(tiers[tier], src)
	}
	sort.Ints(tierOrder)
	out := make([]catalog.OnlineVideoSource, 0, len(ranked))
	for _, tier := range tierOrder {
		out = append(out, interleaveBySource(tiers[tier])...)
	}
	return out
}
