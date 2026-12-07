package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

const (
	defaultDanbooruBaseURL  = "https://danbooru.donmai.us"
	defaultSafebooruBaseURL = "https://safebooru.org"
)

var (
	reNonAlnumBooru = regexp.MustCompile(`[^a-z0-9]+`)
	reBooruParen    = regexp.MustCompile(`^(.+?)_\(([^)]+)\)$`)
)

func toBooruTag(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	s = reNonAlnumBooru.ReplaceAllString(s, "_")
	return strings.Trim(s, "_")
}

func normalizeBooruCompareKey(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if m := reBooruParen.FindStringSubmatch(s); len(m) == 3 {
		s = m[1]
	}
	return reNonAlnumBooru.ReplaceAllString(s, "")
}

// booruCopyrightMatchesTitle checks whether any space-separated copyright tag
// matches one of the known anime titles.
func booruCopyrightMatchesTitle(copyrightTags string, animeTitles []string) bool {
	if len(animeTitles) == 0 {
		return false
	}
	normTitles := make([]string, 0, len(animeTitles))
	for _, t := range animeTitles {
		if k := normalizeBooruCompareKey(t); len(k) >= 3 {
			normTitles = append(normTitles, k)
		}
	}
	if len(normTitles) == 0 {
		return false
	}
	for _, tag := range strings.Fields(copyrightTags) {
		kTag := normalizeBooruCompareKey(tag)
		if len(kTag) < 3 {
			continue
		}
		for _, kTitle := range normTitles {
			if kTag == kTitle {
				return true
			}
			// Allow prefix/containment for long normalized titles (e.g. "sousounofrieren" vs "frieren").
			if len(kTag) >= 6 && len(kTitle) >= 6 && (strings.Contains(kTag, kTitle) || strings.Contains(kTitle, kTag)) {
				return true
			}
			if catalog.ComputeTitleSimilarity(strings.ReplaceAll(tag, "_", " "), strings.ReplaceAll(kTitle, "_", " ")) >= 0.7 {
				return true
			}
		}
	}
	return false
}

func extractLatinBooruNames(names []string) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, raw := range names {
		trimmed := strings.TrimSpace(raw)
		if !reLatinAliasCheck.MatchString(trimmed) {
			continue
		}
		tag := toBooruTag(trimmed)
		if len(tag) < 2 {
			continue
		}
		if _, dup := seen[tag]; dup {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
		if len(out) >= 2 {
			break
		}
	}
	return out
}

func danbooruTagMatchesAnime(tagName string, animeTitles []string) bool {
	m := reBooruParen.FindStringSubmatch(strings.ToLower(strings.TrimSpace(tagName)))
	if len(m) != 3 {
		return true // no series disambiguator on tag; post-level copyright check will verify
	}
	return booruCopyrightMatchesTitle(m[2], animeTitles)
}

func resolveDanbooruCharacterTag(ctx context.Context, client *http.Client, baseURL string, snakeNames, animeTitles []string) string {
	for _, sn := range snakeNames {
		var tags []struct {
			Name         string `json:"name"`
			PostCount    int    `json:"post_count"`
			IsDeprecated bool   `json:"is_deprecated"`
		}
		endpoint := fmt.Sprintf("%s/tags.json?search%%5Bname_matches%%5D=*%s*&search%%5Bcategory%%5D=4&search%%5Border%%5D=count&limit=8", baseURL, url.QueryEscape(sn))
		if err := doGetJSON(ctx, client, endpoint, map[string]string{"User-Agent": "DubDeskStudio/2.0"}, &tags); err != nil {
			continue
		}
		for _, t := range tags {
			if t.IsDeprecated || t.PostCount <= 0 {
				continue
			}
			if !danbooruTagMatchesAnime(t.Name, animeTitles) {
				continue
			}
			baseTag := t.Name
			if m := reBooruParen.FindStringSubmatch(t.Name); len(m) == 3 {
				baseTag = m[1]
			}
			if baseTag == sn || strings.Contains(baseTag, sn) {
				return t.Name
			}
		}
	}
	if len(snakeNames) > 0 {
		return snakeNames[0]
	}
	return ""
}

func fetchDanbooruFanArt(ctx context.Context, client *http.Client, baseURL, charTag string, animeTitles []string) ([]string, string) {
	if charTag == "" || len(animeTitles) == 0 {
		return nil, ""
	}
	var posts []struct {
		Rating             string `json:"rating"`
		IsDeleted          bool   `json:"is_deleted"`
		IsFlagged          bool   `json:"is_flagged"`
		TagCountCharacter  int    `json:"tag_count_character"`
		TagStringCharacter string `json:"tag_string_character"`
		TagStringCopyright string `json:"tag_string_copyright"`
		LargeFileURL       string `json:"large_file_url"`
		FileURL            string `json:"file_url"`
		PreviewFileURL     string `json:"preview_file_url"`
	}
	endpoint := fmt.Sprintf("%s/posts.json?tags=%s+rating:general&limit=14", baseURL, url.QueryEscape(charTag))
	if err := doGetJSON(ctx, client, endpoint, map[string]string{"User-Agent": "DubDeskStudio/2.0"}, &posts); err != nil {
		return nil, ""
	}
	seen := make(map[string]struct{})
	var urls []string
	var matchedCopyright string
	for _, p := range posts {
		if p.IsDeleted || p.IsFlagged || p.Rating != "g" {
			continue
		}
		if p.TagCountCharacter != 1 {
			continue
		}
		if !slices.Contains(strings.Fields(p.TagStringCharacter), charTag) {
			continue
		}
		if !booruCopyrightMatchesTitle(p.TagStringCopyright, animeTitles) {
			continue
		}
		if matchedCopyright == "" {
			for _, ct := range strings.Fields(p.TagStringCopyright) {
				if booruCopyrightMatchesTitle(ct, animeTitles) {
					matchedCopyright = ct
					break
				}
			}
		}
		img := catalog.SanitizeHTTPSURL(p.LargeFileURL)
		if img == "" {
			img = catalog.SanitizeHTTPSURL(p.FileURL)
		}
		if img == "" {
			img = catalog.SanitizeHTTPSURL(p.PreviewFileURL)
		}
		if img == "" {
			continue
		}
		if _, dup := seen[img]; dup {
			continue
		}
		seen[img] = struct{}{}
		urls = append(urls, img)
		if len(urls) >= 8 {
			break
		}
	}
	return urls, matchedCopyright
}

func fetchSafebooruFanArt(ctx context.Context, client *http.Client, baseURL, charTag, copyrightTag string, animeTitles []string) []string {
	if charTag == "" || len(animeTitles) == 0 {
		return nil
	}
	var tagsQuery string
	if copyrightTag != "" {
		tagsQuery = charTag + "+" + url.QueryEscape(copyrightTag)
	} else {
		tagsQuery = url.QueryEscape(charTag)
	}
	var posts []struct {
		Rating     string `json:"rating"`
		Tags       string `json:"tags"`
		SampleURL  string `json:"sample_url"`
		FileURL    string `json:"file_url"`
		PreviewURL string `json:"preview_url"`
	}
	endpoint := fmt.Sprintf("%s/index.php?page=dapi&s=post&q=index&json=1&limit=14&tags=%s", baseURL, tagsQuery)
	if err := doGetJSON(ctx, client, endpoint, map[string]string{"User-Agent": "DubDeskStudio/2.0"}, &posts); err != nil {
		return nil
	}
	seen := make(map[string]struct{})
	var urls []string
	for _, p := range posts {
		if p.Rating != "general" && p.Rating != "safe" {
			continue
		}
		postTags := strings.Fields(strings.ToLower(p.Tags))
		if !slices.Contains(postTags, strings.ToLower(charTag)) {
			continue
		}
		if !booruCopyrightMatchesTitle(p.Tags, animeTitles) {
			continue
		}
		img := catalog.SanitizeHTTPSURL(p.SampleURL)
		if img == "" {
			img = catalog.SanitizeHTTPSURL(p.FileURL)
		}
		if img == "" {
			img = catalog.SanitizeHTTPSURL(p.PreviewURL)
		}
		if img == "" {
			continue
		}
		if _, dup := seen[img]; dup {
			continue
		}
		seen[img] = struct{}{}
		urls = append(urls, img)
		if len(urls) >= 8 {
			break
		}
	}
	return urls
}

// FetchCharacterFanArt fetches SFW fan art from Danbooru and Safebooru strictly
// scoped to the given character names and anime titles.
func FetchCharacterFanArt(
	ctx context.Context,
	client *http.Client,
	danbooruBase, safebooruBase string,
	primaryCharName, primaryAnimeTitle string,
	charNames, animeTitles []string,
) []catalog.CharacterSearchResult {
	if client == nil || len(animeTitles) == 0 {
		return nil
	}
	snakeNames := extractLatinBooruNames(charNames)
	if len(snakeNames) == 0 {
		return nil
	}
	dBase := strings.TrimRight(danbooruBase, "/")
	if dBase == "" {
		dBase = defaultDanbooruBaseURL
	}
	sBase := strings.TrimRight(safebooruBase, "/")
	if sBase == "" {
		sBase = defaultSafebooruBaseURL
	}

	charTag := resolveDanbooruCharacterTag(ctx, client, dBase, snakeNames, animeTitles)
	if charTag == "" {
		return nil
	}

	danbooruURLs, copyrightTag := fetchDanbooruFanArt(ctx, client, dBase, charTag, animeTitles)

	var safebooruURLs []string
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		safebooruURLs = fetchSafebooruFanArt(ctx, client, sBase, charTag, copyrightTag, animeTitles)
	}()
	wg.Wait()

	var out []catalog.CharacterSearchResult
	if len(danbooruURLs) > 0 {
		out = append(out, catalog.CharacterSearchResult{
			ID:         "fanart-danbooru-" + charTag,
			Name:       primaryCharName,
			Role:       "Supporting",
			Avatar:     danbooruURLs[0],
			Avatars:    danbooruURLs,
			AnimeTitle: primaryAnimeTitle,
			Source:     "Фан-арт · Danbooru",
		})
	}
	if len(safebooruURLs) > 0 {
		// Deduplicate against Danbooru URLs by keeping unique ones.
		seen := make(map[string]struct{}, len(danbooruURLs))
		for _, u := range danbooruURLs {
			seen[u] = struct{}{}
		}
		uniqueSafe := make([]string, 0, len(safebooruURLs))
		for _, u := range safebooruURLs {
			if _, dup := seen[u]; !dup {
				uniqueSafe = append(uniqueSafe, u)
			}
		}
		if len(uniqueSafe) > 0 {
			out = append(out, catalog.CharacterSearchResult{
				ID:         "fanart-safebooru-" + charTag,
				Name:       primaryCharName,
				Role:       "Supporting",
				Avatar:     uniqueSafe[0],
				Avatars:    uniqueSafe,
				AnimeTitle: primaryAnimeTitle,
				Source:     "Фан-арт · Safebooru",
			})
		}
	}
	return out
}
