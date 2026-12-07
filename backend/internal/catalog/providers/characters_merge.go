package providers

import (
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

var reLatinAliasCheck = regexp.MustCompile(`(?i)^[a-z0-9 .,'’-]{2,}$`)

// sortCharacterResultsForDisplay puts illustrated characters first, then main
// roles, while keeping the provider's relevance order for equal candidates.
func sortCharacterResultsForDisplay(chars []catalog.CharacterSearchResult) {
	sort.SliceStable(chars, func(i, j int) bool {
		ai, aj := strings.TrimSpace(chars[i].Avatar) != "", strings.TrimSpace(chars[j].Avatar) != ""
		if ai != aj {
			return ai
		}
		mi, mj := strings.EqualFold(chars[i].Role, "Main"), strings.EqualFold(chars[j].Role, "Main")
		if mi != mj {
			return mi
		}
		return false
	})
}

func hasCyrillic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

func appendUniqueAvatar(avatars []string, raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return avatars
	}
	for _, existing := range avatars {
		if existing == trimmed {
			return avatars
		}
	}
	return append(avatars, trimmed)
}

func collectAnimeTitles(a, b, c, d string, extra []string) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(s string) {
		t := strings.TrimSpace(s)
		if t == "" {
			return
		}
		k := strings.ToLower(t)
		if _, dup := seen[k]; dup {
			return
		}
		seen[k] = struct{}{}
		out = append(out, t)
	}
	add(a)
	add(b)
	add(c)
	add(d)
	for _, s := range extra {
		add(s)
	}
	return out
}

func characterExactMatches(query string, ch catalog.CharacterSearchResult) bool {
	qTrim := strings.TrimSpace(query)
	if qTrim == "" {
		return true
	}
	candidates := append([]string{ch.Name, ch.NativeName}, ch.Aliases...)
	return characterNamesMatch([]string{qTrim}, candidates)
}

func characterTokenMatches(query string, ch catalog.CharacterSearchResult) bool {
	if characterExactMatches(query, ch) {
		return true
	}
	qTokens := catalog.TokenizeTitle(query)
	if len(qTokens) == 0 {
		return false
	}
	candidates := append([]string{ch.Name, ch.NativeName}, ch.Aliases...)
	for _, cand := range candidates {
		cTokens := catalog.TokenizeTitle(cand)
		if len(cTokens) == 0 {
			continue
		}
		matchedAll := true
		for _, qt := range qTokens {
			pqt := catalog.PhoneticCharKey(qt)
			found := false
			for _, ct := range cTokens {
				if qt == ct {
					found = true
					break
				}
				if len(pqt) >= 3 && catalog.HasCyrillic(qt) != catalog.HasCyrillic(ct) {
					if pct := catalog.PhoneticCharKey(ct); len(pct) >= 3 && pqt == pct {
						found = true
						break
					}
				}
			}
			if !found {
				matchedAll = false
				break
			}
		}
		if matchedAll {
			return true
		}
	}
	return false
}

func characterMatchesTitleContext(ch catalog.CharacterSearchResult, resolvedMAL int64, mappedTitle string) bool {
	if resolvedMAL > 0 {
		if ch.MALID == resolvedMAL {
			return true
		}
		for _, id := range ch.MediaMALIDs {
			if id == resolvedMAL {
				return true
			}
		}
	}
	if mappedTitle != "" {
		titles := append([]string{ch.AnimeTitle}, ch.MediaTitles...)
		for _, t := range titles {
			if t == "" {
				continue
			}
			if catalog.ComputeTitleSimilarity(mappedTitle, t) >= 0.65 {
				return true
			}
		}
	}
	return false
}

func mergeCharacterCandidateIfMatched(combined []catalog.CharacterSearchResult, cand catalog.CharacterSearchResult, preferRu bool) []catalog.CharacterSearchResult {
	candNames := append([]string{cand.Name}, cand.Aliases...)
	for i := range combined {
		dup := &combined[i]
		exNames := append([]string{dup.Name}, dup.Aliases...)
		if characterNamesMatch(candNames, exNames) {
			if preferRu && hasCyrillic(cand.Name) && !hasCyrillic(dup.Name) {
				dup.Aliases = buildCharacterAliases(append([]string{dup.Name}, append(dup.Aliases, candNames...)...)...)
				dup.Name = cand.Name
			} else {
				dup.Aliases = buildCharacterAliases(append(dup.Aliases, candNames...)...)
			}
			dup.Avatars = appendUniqueAvatar(dup.Avatars, dup.Avatar)
			dup.Avatars = appendUniqueAvatar(dup.Avatars, cand.Avatar)
			for _, av := range cand.Avatars {
				dup.Avatars = appendUniqueAvatar(dup.Avatars, av)
			}
			if dup.Avatar == "" {
				dup.Avatar = cand.Avatar
			}
			return combined
		}
	}
	return combined
}

func mergeCharacterCandidate(combined []catalog.CharacterSearchResult, cand catalog.CharacterSearchResult, preferRu bool) []catalog.CharacterSearchResult {
	cand.Avatars = appendUniqueAvatar(cand.Avatars, cand.Avatar)
	candNames := append([]string{cand.Name}, cand.Aliases...)
	for i := range combined {
		dup := &combined[i]
		exNames := append([]string{dup.Name}, dup.Aliases...)
		matched := false
		for _, cn := range candNames {
			for _, en := range exNames {
				if catalog.NormalizeCharNameKey(cn) == catalog.NormalizeCharNameKey(en) {
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
		if matched {
			if preferRu && hasCyrillic(cand.Name) && !hasCyrillic(dup.Name) {
				dup.Aliases = buildCharacterAliases(append([]string{dup.Name}, append(dup.Aliases, candNames...)...)...)
				dup.Name = cand.Name
			} else {
				dup.Aliases = buildCharacterAliases(append(dup.Aliases, candNames...)...)
			}
			if dup.Gender == "" {
				dup.Gender = cand.Gender
			}
			dup.Avatars = appendUniqueAvatar(dup.Avatars, dup.Avatar)
			dup.Avatars = appendUniqueAvatar(dup.Avatars, cand.Avatar)
			for _, av := range cand.Avatars {
				dup.Avatars = appendUniqueAvatar(dup.Avatars, av)
			}
			if dup.Avatar == "" {
				dup.Avatar = cand.Avatar
			}
			if dup.AnimeTitle == "" {
				dup.AnimeTitle = cand.AnimeTitle
			}
			if dup.Note == "" {
				dup.Note = cand.Note
			}
			if dup.AniDBID == 0 {
				dup.AniDBID = cand.AniDBID
			}
			if cand.Source == "AniDB" {
				dup.Source = "AniDB"
			}
			return combined
		}
	}
	return append(combined, cand)
}
