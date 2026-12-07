package providers

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"sync"
)

// NyaaTorrentSearchItem represents an interactive Nyaa.si torrent search result.
type NyaaTorrentSearchItem struct {
	Title         string `json:"title"`
	InfoHash      string `json:"info_hash"`
	Magnet        string `json:"magnet"`
	NyaaURL       string `json:"nyaa_url,omitempty"`
	Seeders       int    `json:"seeders"`
	Size          string `json:"size"`
	Category      string `json:"category"` // "raw" | "clean_web" | "other"
	Quality       string `json:"quality"`
	IsCleanRaw    bool   `json:"is_clean_raw"`
	Trusted       bool   `json:"trusted"`
	SourceTracker string `json:"source_tracker,omitempty"`
}

// SearchNyaaTorrentsInteractive searches Nyaa.si RSS, Knaben, and TorrentsCSV concurrently for the UI torrent browser.
// filterMode: "raw" (c=1_4), "clean_web" (c=1_4 + clean c=1_2 groups), or "all" (c=1_0).
func SearchNyaaTorrentsInteractive(ctx context.Context, client *http.Client, query, filterMode string, trustedOnly bool) ([]NyaaTorrentSearchItem, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []NyaaTorrentSearchItem{}, nil
	}

	type catSpec struct {
		cat          string
		requireClean bool
		label        string
	}
	categories := []catSpec{
		{"1_4", false, "raw"},
	}
	mode := strings.ToLower(strings.TrimSpace(filterMode))
	switch mode {
	case "clean_web":
		categories = append(categories, catSpec{"1_2", true, "clean_web"})
	case "all":
		categories = []catSpec{
			{"1_4", false, "raw"},
			{"1_0", false, "other"},
		}
	}

	type sourcedItem struct {
		item         NyaaItem
		catLabel     string
		requireClean bool
		tracker      string
	}
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		rawList  []sourcedItem
		firstErr error
	)

	// 1. Nyaa.si RSS categories
	for _, c := range categories {
		cs := c
		wg.Add(1)
		go func() {
			defer wg.Done()
			items, err := SearchNyaaRSS(ctx, client, cs.cat, q)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				return
			}
			for _, it := range items {
				rawList = append(rawList, sourcedItem{
					item:         it,
					catLabel:     cs.label,
					requireClean: cs.requireClean,
					tracker:      "nyaa.si",
				})
			}
		}()
	}

	// 2. Knaben Anime index (Nyaa/RuTracker mirror)
	wg.Add(1)
	go func() {
		defer wg.Done()
		items, err := SearchKnabenAnimeTorrents(ctx, client, q, 25)
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, it := range items {
			lbl := "clean_web"
			reqClean := true
			if it.CategoryID == "1_4" {
				lbl = "raw"
				reqClean = false
			}
			if mode == "raw" && it.CategoryID != "1_4" {
				continue
			}
			if mode == "all" {
				reqClean = false
			}
			rawList = append(rawList, sourcedItem{
				item:         it,
				catLabel:     lbl,
				requireClean: reqClean,
				tracker:      "knaben",
			})
		}
	}()

	// 3. TorrentsCSV (strictly trusted clean-video groups)
	wg.Add(1)
	go func() {
		defer wg.Done()
		items, err := SearchTorrentsCSVTorrents(ctx, client, q, 25)
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, it := range items {
			lbl := "clean_web"
			if it.CategoryID == "1_4" {
				lbl = "raw"
			}
			if mode == "raw" && it.CategoryID != "1_4" {
				continue
			}
			rawList = append(rawList, sourcedItem{
				item:         it,
				catLabel:     lbl,
				requireClean: mode != "all",
				tracker:      "torrents-csv",
			})
		}
	}()

	// 4. Tokyo Toshokan RSS
	wg.Add(1)
	go func() {
		defer wg.Done()
		items, err := SearchTokyoToshokanRSS(ctx, client, q, mode == "raw")
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, it := range items {
			lbl := "clean_web"
			reqClean := true
			if it.CategoryID == "1_4" {
				lbl = "raw"
				reqClean = false
			}
			if mode == "all" {
				reqClean = false
			}
			rawList = append(rawList, sourcedItem{
				item:         it,
				catLabel:     lbl,
				requireClean: reqClean,
				tracker:      "tokyotosho",
			})
		}
	}()

	wg.Wait()

	seen := make(map[string]int) // infoHash -> index in out
	out := make([]NyaaTorrentSearchItem, 0, 40)
	for _, entry := range rawList {
		it := entry.item
		if it.InfoHash == "" || it.Seeders <= 0 || reNSFWBlock.MatchString(it.Title) {
			continue
		}
		if qH := ParseVideoQualityHeight(it.Title); qH > 0 && qH < 460 {
			continue
		}
		if trustedOnly && !it.Trusted {
			continue
		}
		isForeignDub := HasForeignDubMarker(it.Title)
		if entry.catLabel != "other" && isForeignDub {
			continue
		}
		if entry.requireClean && !reNyaaCleanWebGroup.MatchString(it.Title) {
			continue
		}

		if existingIdx, exists := seen[it.InfoHash]; exists {
			if it.Trusted && !out[existingIdx].Trusted {
				out[existingIdx].Trusted = true
			}
			if it.Seeders > out[existingIdx].Seeders {
				out[existingIdx].Seeders = it.Seeders
			}
			continue
		}

		catLabel := entry.catLabel
		isClean := !isForeignDub && (entry.catLabel == "raw" || entry.catLabel == "clean_web" || reNyaaCleanWebGroup.MatchString(it.Title))
		if catLabel == "other" && !isForeignDub && it.CategoryID == "1_4" {
			catLabel = "raw"
			isClean = true
		} else if catLabel == "other" && !isForeignDub && reNyaaCleanWebGroup.MatchString(it.Title) {
			catLabel = "clean_web"
			isClean = true
		}

		magnet := buildMagnetURL(it.InfoHash, it.Title)
		nyaaURL := ""
		if strings.HasPrefix(it.Link, "https://") {
			nyaaURL = strings.Replace(it.Link, "/download/", "/view/", 1)
			nyaaURL = strings.TrimSuffix(nyaaURL, ".torrent")
		}

		seen[it.InfoHash] = len(out)
		out = append(out, NyaaTorrentSearchItem{
			Title:         it.Title,
			InfoHash:      it.InfoHash,
			Magnet:        magnet,
			NyaaURL:       nyaaURL,
			Seeders:       it.Seeders,
			Size:          it.Size,
			Category:      catLabel,
			Quality:       extractQualityLabel(it.Title),
			IsCleanRaw:    isClean,
			Trusted:       it.Trusted,
			SourceTracker: entry.tracker,
		})
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	has720Plus := false
	for _, it := range out {
		if ParseVideoQualityHeight(it.Quality) >= 700 {
			has720Plus = true
			break
		}
	}
	if has720Plus {
		filtered := make([]NyaaTorrentSearchItem, 0, len(out))
		for _, it := range out {
			if h := ParseVideoQualityHeight(it.Quality); h > 0 && h < 700 {
				continue
			}
			filtered = append(filtered, it)
		}
		out = filtered
	}
	sort.SliceStable(out, func(i, j int) bool {
		hi := ParseVideoQualityHeight(out[i].Quality)
		hj := ParseVideoQualityHeight(out[j].Quality)
		sub720i := hi > 0 && hi < 700
		sub720j := hj > 0 && hj < 700
		if sub720i != sub720j {
			return !sub720i
		}
		ci := reCrunchyroll.MatchString(out[i].Title)
		cj := reCrunchyroll.MatchString(out[j].Title)
		if ci != cj {
			return ci
		}
		if out[i].Trusted != out[j].Trusted {
			return out[i].Trusted
		}
		if out[i].IsCleanRaw != out[j].IsCleanRaw {
			return out[i].IsCleanRaw
		}
		return out[i].Seeders > out[j].Seeders
	})
	if len(out) > 50 {
		out = out[:50]
	}
	return out, nil
}
