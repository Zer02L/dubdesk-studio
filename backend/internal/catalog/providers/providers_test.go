package providers_test

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog/providers"
)

func TestMediaClassifiersAndScoreEpisodeFilename(t *testing.T) {
	if !providers.HasRawNoSubMarker("[Ohys-Raws] Cowboy Bebop - 01 (BD 1920x1080).mp4") {
		t.Fatal("expected Ohys-Raws to match RAW marker")
	}
	if providers.HasRawNoSubMarker("[Erai-raws] Frieren - 01 [1080p][Multiple Subtitle].mkv") {
		t.Fatal("Erai-raws softsub release must not falsely match bare RAW token")
	}
	if !providers.HasWrongSeasonMarker("Attack on Titan Season 2 Episode 01", 1) {
		t.Fatal("expected Season 2 marker rejection when looking for season 1")
	}
	if providers.HasWrongSeasonMarker("Attack on Titan Season 2 Episode 01", 2) {
		t.Fatal("did not expect Season 2 marker rejection when looking for season 2")
	}

	if got := providers.ScoreEpisodeFilename("[SubsPlease] Frieren - 05 (1080p) [ABCDEF12].mkv", 5); got < 80 {
		t.Fatalf("expected >=80 score for ep 05, got %d", got)
	}
	if got := providers.ScoreEpisodeFilename("Cowboy Bebop S01E05 [1080p].mp4", 5); got != 100 {
		t.Fatalf("expected 100 score for S01E05, got %d", got)
	}
	if got := providers.ScoreEpisodeFilename("Cowboy Bebop S01E06 [1080p].mp4", 5); got != 0 {
		t.Fatalf("expected 0 score for wrong episode E06, got %d", got)
	}
	if got := providers.ScoreEpisodeFilename("Frieren Ep 01-04 Batch.mkv", 2); got != 0 {
		t.Fatalf("expected 0 score for batch range 01-04, got %d", got)
	}

	subClean := providers.ClassifyVideoSubtitles(nil, "Frieren - 05 (BD 1080p) Без субтитров.mp4", "", false, false)
	if !subClean.Allowed || subClean.Mode != "none" || subClean.TierRank != 10 {
		t.Fatalf("unexpected clean subtitle classification: %+v", subClean)
	}
	subRu := providers.ClassifyVideoSubtitles(nil, "Frieren - 05 [RUS SUB].mp4", "", false, false)
	if !subRu.Allowed || subRu.Mode != "ru" {
		t.Fatalf("expected RU sub classification, got %+v", subRu)
	}
	subForeign := providers.ClassifyVideoSubtitles(nil, "Frieren - 05 VOSTFR.mp4", "", false, false)
	if subForeign.Allowed {
		t.Fatalf("expected VOSTFR foreign hardsub rejection")
	}
}

func TestPlayerJSParserAndYummyAnimeTVHTML(t *testing.T) {
	spec := `file=[720p]https://cdnjoyka.ru/v/ep5_720.mp4,[1080p]https://cdnjoyka.ru/v/ep5_1080.mp4&amp;poster=x.jpg`
	quals := providers.ParsePlayerJSQualityUrls(spec)
	if len(quals) != 2 || quals[0].Quality != "720p" || quals[1].Quality != "1080p" {
		t.Fatalf("unexpected PlayerJS parse result: %+v", quals)
	}

	html := `
	<div class="fast-search">
	  <a href="/4722-frieren-beyond.html" class="fast-search-result-item"><b>Провожающая в последний путь Фрирен</b> (2023)</a>
	  <a href="/4723-cowboy-bebop.html" class="fast-search-result-item"><b>Ковбой Бибоп</b> (1998)</a>
	</div>`
	cards := providers.ParseYummyAnimeTVSearchHTML(html)
	if len(cards) != 2 || cards[0].ID != "4722" || cards[0].Year != 2023 || cards[1].Title != "Ковбой Бибоп" {
		t.Fatalf("unexpected YummyAnimeTV cards: %+v", cards)
	}
}

func TestDecodeKodikLink(t *testing.T) {
	orig := "//kodik-cdn.com/hls/sample/720.mp4:hls:manifest.m3u8"
	b64 := base64.StdEncoding.EncodeToString([]byte(orig))
	// Rotate ASCII letters forward by 13 (ROT13) just like Kodik links
	var shifted strings.Builder
	for i := 0; i < len(b64); i++ {
		c := b64[i]
		switch {
		case c >= 'A' && c <= 'Z':
			shifted.WriteByte('A' + byte((int(c-'A')+13)%26))
		case c >= 'a' && c <= 'z':
			shifted.WriteByte('a' + byte((int(c-'a')+13)%26))
		default:
			shifted.WriteByte(c)
		}
	}
	got := providers.DecodeKodikLink(shifted.String())
	if got != "https:"+orig {
		t.Fatalf("expected https:%s, got %q", orig, got)
	}
}

func TestAniDBParsingAndXML(t *testing.T) {
	aid, cid, rem := providers.ParseAniDBURLOrID("https://anidb.net/anime/23")
	if aid != 23 || cid != 0 || rem != "" {
		t.Fatalf("unexpected AniDB anime parse: aid=%d cid=%d rem=%q", aid, cid, rem)
	}
	aid, cid, rem = providers.ParseAniDBURLOrID("https://evil.example/anime/23")
	if aid != 0 || cid != 0 || rem == "" {
		t.Fatalf("must not treat non-anidb domain as anime ID")
	}

	xmlData := `<anime id="23"><titles><title type="main">Cowboy Bebop</title></titles>
	<characters>
	  <character id="101" type="main character in">
	    <name>Spike Spiegel</name><gender>male</gender><picture>spike.jpg</picture>
	    <description>Bounty hunter [url=https://anidb.net/ch101]link[/url].</description>
	  </character>
	  <character id="102" type="secondary cast in">
	    <name>Faye Valentine</name><gender>female</gender>
	  </character>
	</characters></anime>`
	chars := providers.ParseAniDBCharactersXML([]byte(xmlData), 23)
	if len(chars) != 2 || chars[0].Name != "Spike Spiegel" || chars[0].Gender != "male" || chars[0].Role != "Main" || chars[1].Gender != "female" {
		t.Fatalf("unexpected AniDB XML parse: %+v", chars)
	}
}

func TestAniLibriaWrappedJSONAndSubtitleAllowlist(t *testing.T) {
	if !providers.IsAllowedSubtitleHost("dl.opensubtitles.org") || providers.IsAllowedSubtitleHost("127.0.0.1") || providers.IsAllowedSubtitleHost("evil.com") {
		t.Fatal("subtitle host allowlist failed")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r
		_, _ = w.Write([]byte(`{"data":[{"id":99,"name":{"main":"Фрирен","english":"Frieren"},"type":{"value":"TV"},"year":2023,"episodes_total":28,"poster":{"optimized":{"src":"/storage/p.jpg"}}}]}`))
	}))
	defer srv.Close()

	al := providers.NewAniLibria(srv.URL, "https://anilibria.top", srv.Client())
	items, err := al.Search(context.Background(), catalog.SearchQuery{Query: "", Type: "anime"})
	if err != nil || len(items) != 1 || items[0].AniLibriaID != 99 || items[0].Poster != "https://anilibria.top/storage/p.jpg" {
		t.Fatalf("expected wrapped AniLibria response parse, err=%v items=%+v", err, items)
	}

	// Verify gzip decompression helper on raw bytes using ValidSubtitleText check
	var gzBuf bytes.Buffer
	zw := gzip.NewWriter(&gzBuf)
	_, _ = zw.Write([]byte("1\n00:00:01,000 --> 00:00:03,000\nПривет, мир!\n"))
	_ = zw.Close()
	if gzBuf.Bytes()[0] != 0x1f || gzBuf.Bytes()[1] != 0x8b {
		t.Fatal("expected gzip magic bytes")
	}
	if _, err := providers.DownloadOnlineSubtitle(context.Background(), http.DefaultClient, "http://127.0.0.1/test.srt"); err == nil {
		t.Fatal("expected SSRF error for non-HTTPS/disallowed subtitle URL")
	}
}

type mockRoundTripper func(*http.Request) (*http.Response, error)

func (f mockRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestShikimoriAliasesCinemetaTVmazeWikidata(t *testing.T) {
	ctx := context.Background()

	// 1. Shikimori: aliases populated from EN+RU and Main sorted before Supporting.
	shikiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/animes/1":
			_, _ = w.Write([]byte(`{"id":1,"name":"Cowboy Bebop","russian":"Ковбой Бибоп","episodes":26,"duration":24,"aired_on":"1998-04-03"}`))
		case "/api/animes/1/roles":
			_, _ = w.Write([]byte(`[
				{"roles":["Supporting"],"character":{"id":10,"name":"Jet Black","russian":"Джет Блэк"}},
				{"roles":["Main"],"character":{"id":11,"name":"Spike Spiegel","russian":"Спайк Шпигель"}}
			]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer shikiSrv.Close()

	shiki := providers.NewShikimori(shikiSrv.URL, shikiSrv.Client())
	shikiDet, err := shiki.Details(ctx, "shikimori:1")
	if err != nil {
		t.Fatalf("Shikimori.Details failed: %v", err)
	}
	if len(shikiDet.Characters) != 2 || shikiDet.Characters[0].Name != "Спайк Шпигель" || shikiDet.Characters[0].Role != "Main" {
		t.Fatalf("expected Main character first, got %+v", shikiDet.Characters)
	}
	joinedAliases := strings.Join(shikiDet.Characters[0].Aliases, "|")
	if !strings.Contains(joinedAliases, "Spike Spiegel") || !strings.Contains(joinedAliases, "Спайк Шпигель") {
		t.Fatalf("expected both EN and RU aliases on Spike, got %v", shikiDet.Characters[0].Aliases)
	}

	// 2. Cinemeta: specials filtered out, episodes sorted by (Season, Number), Title & Aired parsed.
	cineSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/meta/series/tt0903747.json" {
			_, _ = w.Write([]byte(`{"meta":{
				"name":"Breaking Bad",
				"cast":["Bryan Cranston"],
				"videos":[
					{"season":0,"episode":1,"name":"Special"},
					{"season":2,"episode":1,"name":"Seven Thirty-Seven","released":"2009-03-08T00:00:00Z"},
					{"season":1,"episode":2,"name":"Cat's in the Bag...","firstAired":"2008-01-27T05:00:00Z"},
					{"season":1,"episode":1,"name":"Pilot","released":"2008-01-20T05:00:00Z"}
				]
			}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer cineSrv.Close()

	cine := providers.NewCinemeta(cineSrv.URL, cineSrv.Client())
	cineDet, err := cine.Details(ctx, "cinemeta:series:tt0903747")
	if err != nil {
		t.Fatalf("Cinemeta.Details failed: %v", err)
	}
	if len(cineDet.Episodes) != 3 {
		t.Fatalf("expected 3 regular episodes (special filtered), got %d: %+v", len(cineDet.Episodes), cineDet.Episodes)
	}
	if cineDet.Episodes[0].Season != 1 || cineDet.Episodes[0].Number != 1 || cineDet.Episodes[0].Title != "Pilot" || cineDet.Episodes[0].Aired != "2008-01-20" {
		t.Fatalf("unexpected first episode: %+v", cineDet.Episodes[0])
	}
	if cineDet.Episodes[2].Season != 2 || cineDet.Episodes[2].Number != 1 {
		t.Fatalf("expected S2E1 sorted third, got %+v", cineDet.Episodes[2])
	}

	// 3. TVmaze: show cast + per-episode guest cast merge.
	tvmazeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/lookup/shows":
			_, _ = w.Write([]byte(`{"id":169,"name":"Breaking Bad","type":"Scripted"}`))
		case "/shows/169":
			_, _ = w.Write([]byte(`{"_embedded":{"cast":[{"person":{"id":1,"name":"Bryan Cranston","gender":"Male"},"character":{"id":10,"name":"Walter White"}}]}}`))
		case "/shows/169/episodebynumber":
			_, _ = w.Write([]byte(`{"id":1001}`))
		case "/episodes/1001/guestcast":
			_, _ = w.Write([]byte(`[{"person":{"id":2,"name":"Guest Actor","gender":"Female"},"character":{"id":20,"name":"Carmen Molina"}}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer tvmazeSrv.Close()

	showCast, err := providers.FetchTVmazeShowCastWithBase(ctx, tvmazeSrv.Client(), tvmazeSrv.URL, "tt0903747")
	if err != nil || len(showCast) != 1 || showCast[0].Name != "Walter White" || showCast[0].Gender != "male" {
		t.Fatalf("unexpected TVmaze show cast: err=%v cast=%+v", err, showCast)
	}
	epCast, err := providers.FetchTVmazeEpisodeCastWithBase(ctx, tvmazeSrv.Client(), tvmazeSrv.URL, "tt0903747", 1, 2)
	if err != nil || len(epCast) != 2 || epCast[1].Name != "Carmen Molina" || epCast[1].Note != "Эпизод S01E02" || epCast[1].Role != "Supporting" {
		t.Fatalf("unexpected TVmaze episode cast: err=%v cast=%+v", err, epCast)
	}

	// 4. Wikidata SPARQL: RU/EN labels, aliases, genders.
	wdSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":{"bindings":[
			{
				"char":{"value":"http://www.wikidata.org/entity/Q123"},
				"charLabel":{"value":"Нео"},
				"charEnLabel":{"value":"Neo"},
				"charGender":{"value":"http://www.wikidata.org/entity/Q6581097"},
				"actorLabel":{"value":"Keanu Reeves"},
				"actorImage":{"value":"http://commons.wikimedia.org/wiki/Special:FilePath/Keanu_Reeves.jpg"}
			}
		]}}`))
	}))
	defer wdSrv.Close()

	wdCast, err := providers.FetchWikidataCastByIMDbWithEndpoint(ctx, wdSrv.Client(), wdSrv.URL, "tt0133093")
	if err != nil || len(wdCast) != 1 || wdCast[0].Name != "Нео" || wdCast[0].Gender != "male" || wdCast[0].Avatar != "https://commons.wikimedia.org/wiki/Special:FilePath/Keanu_Reeves.jpg?width=320" {
		t.Fatalf("unexpected Wikidata cast: err=%v cast=%+v", err, wdCast)
	}
}

func TestVideoPriorityAndSubtitleMovieQueries(t *testing.T) {
	// 1. DedupeAndSortVideoSources excludes RU dubs and orders YummyAnime original-audio first
	// (clean -> ru -> en; ru_yummyanime/yummyanime_tv -> kodik_yummy) ahead of non-YummyAnime providers.
	candidates := []providers.RankedVideoCandidate{
		{Rank: 1, Source: catalog.OnlineVideoSource{ID: "dub", Provider: "anilibria", StreamURL: "https://ex/dub.mp4", StreamType: "mp4", IsOriginalAudio: false, HasRussianDub: true}},
		{Rank: 1, Source: catalog.OnlineVideoSource{ID: "dub-lang", Provider: "jutsu_tv", StreamURL: "https://ex/dub-lang.mp4", StreamType: "mp4", IsOriginalAudio: false, Language: "ru", AudioType: "dub"}},
		{Rank: 2, Source: catalog.OnlineVideoSource{ID: "en-sub", Provider: "rutube", StreamURL: "https://ex/ensub.mp4", StreamType: "mp4", IsOriginalAudio: true, HasSubtitles: true, SubtitleMode: "en"}},
		{Rank: 5, Source: catalog.OnlineVideoSource{ID: "ru-joy", Provider: "otakujoy", StreamURL: "https://ex/rujoy.mp4", StreamType: "mp4", IsOriginalAudio: true, HasSubtitles: true, SubtitleMode: "ru"}},
		{Rank: 44, Source: catalog.OnlineVideoSource{ID: "ru-oldyummy", Provider: "kodik_yummy", StreamURL: "https://ex/ruoldyummy.mp4", StreamType: "mp4", IsOriginalAudio: true, HasSubtitles: true, SubtitleMode: "ru"}},
		{Rank: 40, Source: catalog.OnlineVideoSource{ID: "ru-yummytv", Provider: "yummyanime_tv", StreamURL: "https://ex/ruyummytv.mp4", StreamType: "mp4", IsOriginalAudio: true, HasSubtitles: true, SubtitleMode: "ru"}},
		{Rank: 1, Source: catalog.OnlineVideoSource{ID: "clean-rutube", Provider: "rutube", StreamURL: "https://ex/clean-rutube.mp4", StreamType: "mp4", IsOriginalAudio: true, HasSubtitles: false, SubtitleMode: "none"}},
		{Rank: 8, Source: catalog.OnlineVideoSource{ID: "clean-anisub", Provider: "anisubtv", StreamURL: "https://ex/clean-anisub.mp4", StreamType: "mp4", IsOriginalAudio: true, HasSubtitles: false, SubtitleMode: "none"}},
		{Rank: 6, Source: catalog.OnlineVideoSource{ID: "clean-oldyummy", Provider: "kodik_yummy", StreamURL: "https://ex/clean-oldyummy.mp4", StreamType: "mp4", IsOriginalAudio: true, HasSubtitles: false, SubtitleMode: "none"}},
		{Rank: 10, Source: catalog.OnlineVideoSource{ID: "clean-yummytv", Provider: "yummyanime_tv", StreamURL: "https://ex/clean-yummytv.mp4", StreamType: "mp4", IsOriginalAudio: true, HasSubtitles: false, SubtitleMode: "none"}},
	}
	sorted := providers.DedupeAndSortVideoSources(candidates)
	wantOrder := []string{"clean-yummytv", "clean-oldyummy", "ru-yummytv", "ru-oldyummy", "clean-anisub", "clean-rutube", "ru-joy", "en-sub"}
	if len(sorted) != len(wantOrder) {
		t.Fatalf("expected %d sorted sources, got %d: %+v", len(wantOrder), len(sorted), sorted)
	}
	for i, wantID := range wantOrder {
		if sorted[i].ID != wantID {
			t.Fatalf("priority mismatch at index %d: want %s, got %s (full order: %+v)", i, wantID, sorted[i].ID, sorted)
		}
	}

	// 1b. 1080p Aksor on ru.yummyani.me (RU subs) outranks 720p Crunchyroll Kodik on ru.yummyani.me and 1080p clean anisub.tv.
	qSorted := providers.DedupeAndSortVideoSources([]providers.RankedVideoCandidate{
		{Rank: 8, Source: catalog.OnlineVideoSource{ID: "anisub-1080", Provider: "anisubtv", SourceSite: "anisub.tv", StreamURL: "https://ex/anisub1080.mp4", StreamType: "mp4", Quality: "1080p", IsOriginalAudio: true, HasSubtitles: false, SubtitleMode: "none"}},
		{Rank: 40, Source: catalog.OnlineVideoSource{ID: "yummy-cr-720", Provider: "ru_yummyanime", SourceSite: "ru.yummyani.me", SourceLabel: "Crunchyroll", Title: "Crunchyroll 720p", StreamURL: "https://ex/yummycr720.m3u8", StreamType: "hls", Quality: "720p", IsOriginalAudio: true, HasSubtitles: true, SubtitleMode: "ru"}},
		{Rank: 36, Source: catalog.OnlineVideoSource{ID: "yummy-aksor-1080", Provider: "ru_yummyanime", SourceSite: "ru.yummyani.me", SourceLabel: "Aksor", Title: "Aksor 1080p", StreamURL: "https://ex/yummyaksor1080.mpd", StreamType: "hls", Quality: "1080p", IsOriginalAudio: true, HasSubtitles: true, SubtitleMode: "ru"}},
	})
	wantQ := []string{"yummy-aksor-1080", "yummy-cr-720", "anisub-1080"}
	if len(qSorted) != len(wantQ) {
		t.Fatalf("expected %d quality-ordered sources, got %d: %+v", len(wantQ), len(qSorted), qSorted)
	}
	for i, wantID := range wantQ {
		if qSorted[i].ID != wantID {
			t.Fatalf("quality/Yummy mismatch at %d: want %s, got %s", i, wantID, qSorted[i].ID)
		}
	}

	// 2. Movie subtitle queries use movie endpoint/imdbid without series season/episode params.
	var mu sync.Mutex
	var requestedURLs []string
	mockClient := &http.Client{
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			requestedURLs = append(requestedURLs, r.URL.String())
			mu.Unlock()
			if strings.Contains(r.URL.Host, "strem.io") {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"subtitles":[{"id":"1","url":"https://dl.opensubtitles.org/sub.srt","lang":"rus","subtitleFileName":"Matrix.srt"}]}`)),
					Header:     make(http.Header),
					Request:    r,
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`[]`)),
				Header:     make(http.Header),
				Request:    r,
			}, nil
		}),
	}

	osProv := providers.NewOpenSubtitles("https://rest.opensubtitles.org", "https://opensubtitles-v3.strem.io", mockClient)
	tracks, err := osProv.Subtitles(context.Background(), catalog.SubtitleQuery{
		IMDbID: "tt0133093",
		Type:   "movie",
	})
	if err != nil || len(tracks) != 1 {
		t.Fatalf("expected 1 OpenSubtitles movie track, err=%v tracks=%+v", err, tracks)
	}

	subSvc := providers.NewSubtitleDiscoveryService(mockClient)
	_, _ = subSvc.SearchExtraSubtitles(context.Background(), catalog.SubtitleQuery{
		IMDbID:  "tt0133093",
		TitleEn: "The Matrix",
		Type:    "movie",
	})

	mu.Lock()
	defer mu.Unlock()
	var sawStremMovie, sawRestMovieWithoutEp bool
	for _, u := range requestedURLs {
		if strings.Contains(u, "/subtitles/movie/tt0133093.json") {
			sawStremMovie = true
		}
		if strings.Contains(u, "rest.opensubtitles.org/search/imdbid-133093/") && !strings.Contains(u, "episode-") && !strings.Contains(u, "season-") {
			sawRestMovieWithoutEp = true
		}
		if strings.Contains(u, "/subtitles/series/tt0133093") {
			t.Fatalf("movie query must NOT call Stremio series endpoint: %s", u)
		}
	}
	if !sawStremMovie || !sawRestMovieWithoutEp {
		t.Fatalf("missing expected movie subtitle URLs (strem=%v rest=%v): %v", sawStremMovie, sawRestMovieWithoutEp, requestedURLs)
	}
}

func TestKodikTranslationOptionsAndYummyAnimeTV(t *testing.T) {
	if !providers.IsCleanOriginalKodikLabel("Оригинал") || !providers.IsCleanOriginalKodikLabel("Японская") || !providers.IsCleanOriginalKodikLabel("Без субтитров") || !providers.IsCleanOriginalKodikLabel("Без озвучки") || !providers.IsCleanOriginalKodikLabel("Японская озвучка") {
		t.Fatal("expected clean original labels to be recognized")
	}
	if providers.IsCleanOriginalKodikLabel("Crunchyroll.Subtitles") || providers.IsCleanOriginalKodikLabel("Японская с субтитрами") || providers.IsCleanOriginalKodikLabel("Без озвучки (субтитры)") {
		t.Fatal("subtitled labels must not be treated as clean no-subtitles")
	}
	for _, allowed := range []string{"Озвучка Оригинал", "Японская озвучка", "Без озвучки", "Без озвучки (субтитры)", "Сабы AniRise"} {
		if !providers.IsAllowedKodikTranslation(allowed) {
			t.Fatalf("expected Kodik original/sub label %q to be allowed", allowed)
		}
	}
	for _, rejected := range []string{"Озвучка AniLibria", "Озвучка AniLibria (Original)", "Оригинал (AniDUB)"} {
		if providers.IsAllowedKodikTranslation(rejected) {
			t.Fatalf("expected Kodik dub label %q to be rejected", rejected)
		}
	}

	kodikSample := `<select>
		<option value="3560" data-id="3560" data-translation-type="voice" data-media-id="55917" data-media-hash="d1d4" data-media-type="serial">#студияБУБНЯЖА (28 эп.)</option>
		<option value="1071" data-id="1071" data-translation-type="subtitles" data-media-id="53978" data-media-hash="609d" data-media-type="serial">AniRise.Subtitles (28 эп.)</option>
		<option value="1291" data-id="1291" data-translation-type="subtitles" data-media-id="53972" data-media-hash="9c1a" data-media-type="serial">Crunchyroll.Subtitles (28 эп.)</option>
		<option value="999" data-id="999" data-translation-type="voice" data-media-id="53999" data-media-hash="ffff" data-media-type="serial">Оригинал (28 эп.)</option>
	</select>`
	opts := providers.ParseKodikTranslationOptions(kodikSample)
	if len(opts) != 3 {
		t.Fatalf("expected 3 allowed translation options (excluding voice dub), got %d: %+v", len(opts), opts)
	}
	if opts[0].TranslationID != "999" || opts[1].TranslationID != "1291" || opts[2].TranslationID != "1071" {
		t.Fatalf("unexpected translation sort order: %+v", opts)
	}

	orig := "//kodik-cdn.com/hls/frieren/720.mp4:hls:manifest.m3u8"
	b64 := base64.StdEncoding.EncodeToString([]byte(orig))

	var mu sync.Mutex
	var requested []string
	client := &http.Client{
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			requested = append(requested, r.URL.String())
			mu.Unlock()
			resp := func(body string) *http.Response {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(body)),
					Header:     make(http.Header),
					Request:    r,
				}
			}
			switch {
			case strings.Contains(r.URL.Host, "yummyanime.tv") && strings.Contains(r.URL.RawQuery, "mod=search"):
				return resp(`<a href="/2573-frieren.html" class="fast-search-result-item"><b>Провожающая в последний путь Фрирен</b> (2023)</a>`), nil
			case strings.Contains(r.URL.Host, "yummyanime.tv") && strings.Contains(r.URL.RawQuery, "mod=player"):
				return resp(`{"status":true,"data":{"src":"https://kodikplayer.com/serial/53972/9c1a/720p"}}`), nil
			case strings.Contains(r.URL.Host, "kodikplayer.com") && r.URL.Path == "/serial/53972/9c1a/720p" && r.URL.RawQuery == "":
				return resp(`<select>
					<option value="3560" data-id="3560" data-translation-type="voice" data-media-id="55917" data-media-hash="d1d4" data-media-type="serial">AniDUB (28 эп.)</option>
					<option value="1291" data-id="1291" data-translation-type="subtitles" data-media-id="53972" data-media-hash="9c1a" data-media-type="serial">Crunchyroll.Subtitles (28 эп.)</option>
				</select>`), nil
			case strings.Contains(r.URL.Host, "kodikplayer.com") && strings.Contains(r.URL.RawQuery, "only_translations=1291") && strings.HasPrefix(r.URL.Path, "/serial/"):
				return resp(`<option value="1" data-id="1211476" data-hash="ephash1">1 серия</option>`), nil
			case strings.Contains(r.URL.Host, "kodikplayer.com") && strings.HasPrefix(r.URL.Path, "/seria/1211476/ephash1"):
				return resp(`urlParams = '{"d":"kodikplayer.com","d_sign":"ds","pd":"yummyanime.tv","pd_sign":"ps","ref":"https://yummyanime.tv/","ref_sign":"rs"}'; vInfo.type = 'seria'; vInfo.id = '1211476'; vInfo.hash = 'ephash1';`), nil
			case strings.Contains(r.URL.Host, "kodikplayer.com") && r.URL.Path == "/ftor":
				return resp(`{"links":{"720":[{"src":"` + b64 + `"}]}}`), nil
			default:
				return resp(""), nil
			}
		}),
	}

	res := providers.SearchYummyAnimeTVEpisodes(context.Background(), client, "Frieren", "Sousou no Frieren", "Провожающая в последний путь Фрирен", 1, 1, true, false)
	if len(res) != 1 || res[0].DubLabel != "Crunchyroll.Subtitles" || res[0].URL != "https:"+orig {
		t.Fatalf("unexpected YummyAnime.tv Kodik result: %+v", res)
	}

	mu.Lock()
	defer mu.Unlock()
	sawOnlyTr := false
	for _, u := range requested {
		if strings.Contains(u, "translations=false&only_translations=1291") {
			sawOnlyTr = true
			break
		}
	}
	if !sawOnlyTr {
		t.Fatalf("expected ?translations=false&only_translations=1291 in Kodik requests, got %v", requested)
	}
}

func TestAnimeCastMergeJikanNormalizationAndTitleFallback(t *testing.T) {
	name, aliases := providers.NormalizeJikanCharName("Spiegel, Spike")
	if name != "Spike Spiegel" || len(aliases) != 2 {
		t.Fatalf("unexpected Jikan name normalization: name=%q aliases=%v", name, aliases)
	}

	alChars := []providers.AniListCharacterMeta{
		{ID: 1, FullName: "Frieren", Role: "Main", Gender: "female", Aliases: []string{"Frieren"}},
		{ID: 2, FullName: "Fern", Role: "Main", Gender: "female", Aliases: []string{"Fern"}},
		{ID: 3, FullName: "Stark", Role: "Main", Gender: "male", Aliases: []string{"Stark"}},
		{ID: 4, FullName: "Himmel", Role: "Supporting", Gender: "male", Aliases: []string{"Himmel"}},
	}
	// Simulate Shikimori alphabetical order where Himmel is beyond index 25.
	var shikiChars []catalog.CatalogCharacter
	for i := 0; i < 27; i++ {
		shikiChars = append(shikiChars, catalog.CatalogCharacter{
			ID:   "shiki-bg-" + string(rune('a'+i)),
			Name: "Персонаж " + string(rune('А'+i)),
			Role: "Supporting",
		})
	}
	shikiChars = append(shikiChars,
		catalog.CatalogCharacter{ID: "shiki-frieren", Name: "Фрирен", Role: "Main", Aliases: []string{"Frieren", "Фрирен"}, Avatar: "https://shikimori.io/f.jpg"},
		catalog.CatalogCharacter{ID: "shiki-himmel", Name: "Химмель", Role: "Supporting", Aliases: []string{"Himmel", "Химмель"}, Avatar: "https://shikimori.io/h.jpg"},
	)

	merged := providers.MergeAnimeCast(alChars, shikiChars, nil, nil, 30)
	if len(merged) != 30 {
		t.Fatalf("expected 30 merged characters, got %d", len(merged))
	}
	if merged[0].Name != "Фрирен" || merged[0].Gender != "female" {
		t.Fatalf("expected Frieren localized as Фрирен with female gender, got %+v", merged[0])
	}
	if merged[3].Name != "Химмель" || merged[3].Gender != "male" || merged[3].Role != "Supporting" {
		t.Fatalf("expected Himmel ranked 4th with Russian name Химмель and male gender, got %+v", merged[3])
	}

	// Verify CharacterSearchService title-only fallback (MALID == 0) + >25 Shikimori Russian merge.
	var shikiRolesJSON strings.Builder
	shikiRolesJSON.WriteString(`[`)
	for i := 0; i < 27; i++ {
		if i > 0 {
			shikiRolesJSON.WriteByte(',')
		}
		shikiRolesJSON.WriteString(`{"roles":["Supporting"],"character":{"id":` + string(rune('1'+i%9)) + `00` + string(rune('0'+i%10)) + `,"name":"Extra ` + string(rune('A'+i)) + `","russian":"Массовка ` + string(rune('А'+i)) + `"}}`)
	}
	shikiRolesJSON.WriteString(`,{"roles":["Main"],"character":{"id":184947,"name":"Frieren","russian":"Фрирен"}}`)
	shikiRolesJSON.WriteString(`,{"roles":["Supporting"],"character":{"id":184311,"name":"Himmel","russian":"Химмель"}}`)
	shikiRolesJSON.WriteString(`]`)

	mockClient := &http.Client{
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			resp := func(body string) *http.Response {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(body)),
					Header:     make(http.Header),
					Request:    r,
				}
			}
			switch {
			case strings.Contains(r.URL.Host, "shikimori") && r.URL.Path == "/api/animes":
				return resp(`[{"id":52991,"name":"Sousou no Frieren","russian":"Провожающая в последний путь Фрирен"}]`), nil
			case strings.Contains(r.URL.Host, "shikimori") && r.URL.Path == "/api/animes/52991/roles":
				return resp(shikiRolesJSON.String()), nil
			case strings.Contains(r.URL.Host, "api.ani.zip"):
				return resp(`{"mappings":{"mal_id":52991,"anidb_id":0}}`), nil
			case strings.Contains(r.URL.Host, "graphql.anilist.co"):
				return resp(`{"data":{"Media":{"idMal":52991,"title":{"english":"Frieren","romaji":"Sousou no Frieren"},"characters":{"edges":[{"role":"MAIN","node":{"id":176754,"name":{"full":"Frieren","native":"フリーレン"},"gender":"Female","image":{"medium":"https://s4.anilist.co/f.jpg"}}},{"role":"SUPPORTING","node":{"id":184311,"name":{"full":"Himmel","native":"ヒンメル"},"gender":"Male","image":{"medium":"https://s4.anilist.co/h.jpg"}}}]}}}}`), nil
			default:
				return resp(`{}`), nil
			}
		}),
	}

	cs := providers.NewCharacterSearchService(mockClient)
	out, err := cs.SearchCharacters(context.Background(), catalog.CharacterSearchQuery{
		Title: "Sousou no Frieren",
		Type:  "anime",
	})
	if err != nil {
		t.Fatalf("SearchCharacters failed: %v", err)
	}
	if len(out.Characters) < 2 {
		t.Fatalf("expected title-resolved anime cast, got %+v", out)
	}
	var sawFrieren, sawHimmel bool
	for _, ch := range out.Characters {
		if ch.Name == "Фрирен" && ch.Gender == "female" {
			sawFrieren = true
		}
		if ch.Name == "Химмель" && ch.Gender == "male" {
			sawHimmel = true
		}
	}
	if !sawFrieren || !sawHimmel {
		t.Fatalf("expected both Фрирен and Химмель localized with gender despite >25 Shikimori entries, got %+v", out.Characters[:min(5, len(out.Characters))])
	}
}

func TestExtraCharacterImageSources(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/jikan/characters/42/pictures"):
			_, _ = w.Write([]byte(`{"data":[{"jpg":{"image_url":"https://cdn.myanimelist.net/images/characters/4/50198.jpg"}}]}`))
		case strings.HasPrefix(r.URL.Path, "/jikan/characters"):
			_, _ = w.Write([]byte(`{"data":[{"mal_id":42,"name":"Spiegel, Spike","name_kanji":"スパイク","images":{"jpg":{"image_url":"https://cdn.myanimelist.net/images/characters/4/50197.jpg"}}}]}`))
		case strings.HasPrefix(r.URL.Path, "/jikan/anime/1/characters"):
			_, _ = w.Write([]byte(`{"data":[{"role":"Main","character":{"mal_id":42,"name":"Spiegel, Spike","images":{"jpg":{"image_url":"https://cdn.myanimelist.net/images/characters/4/50197.jpg"}}}}]}`))
		case strings.HasPrefix(r.URL.Path, "/kitsu/characters"):
			_, _ = w.Write([]byte(`{"data":[{"id":"7","attributes":{"canonicalName":"Faye Valentine","names":{"en":"Faye Valentine","ja_jp":"フェイ"},"image":{"medium":"https://media.kitsu.app/characters/images/7/medium.jpg"}}}]}`))
		case strings.HasPrefix(r.URL.Path, "/wiki"):
			_, _ = w.Write([]byte(`{"query":{"pages":{"101":{"pageid":101,"index":1,"title":"Walter White","thumbnail":{"source":"https://upload.wikimedia.org/wikipedia/en/0/03/Walter_White_S5B.png"},"terms":{"description":["fictional character"]}}}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	jk := providers.SearchJikanCharacters(ctx, srv.Client(), srv.URL+"/jikan", "Spike")
	if len(jk) != 1 || jk[0].Name != "Spike Spiegel" || jk[0].Avatar != "https://cdn.myanimelist.net/images/characters/4/50197.jpg" {
		t.Fatalf("unexpected Jikan chars: %+v", jk)
	}

	kt := providers.SearchKitsuCharacters(ctx, srv.Client(), srv.URL+"/kitsu", "Faye")
	if len(kt) != 1 || kt[0].Name != "Faye Valentine" || kt[0].Avatar != "https://media.kitsu.app/characters/images/7/medium.jpg" {
		t.Fatalf("unexpected Kitsu chars: %+v", kt)
	}

	wk := providers.SearchWikipediaCharacters(ctx, srv.Client(), srv.URL+"/wiki", srv.URL+"/wiki", "Walter White")
	if len(wk) != 1 || wk[0].Name != "Walter White" || wk[0].Avatar != "https://upload.wikimedia.org/wikipedia/en/0/03/Walter_White_S5B.png" {
		t.Fatalf("unexpected Wikipedia chars: %+v", wk)
	}

	// Verify CharacterSearchService merges Jikan + Kitsu + Wikipedia when no title filter is set.
	cs := providers.NewCharacterSearchService(srv.Client())
	cs.ShikimoriBaseURL = srv.URL + "/empty"
	cs.JikanBaseURL = srv.URL + "/jikan"
	cs.KitsuBaseURL = srv.URL + "/kitsu"
	cs.WikiRuBaseURL = srv.URL + "/wiki"
	cs.WikiEnBaseURL = srv.URL + "/wiki"
	cs.DanbooruBaseURL = srv.URL + "/empty"
	cs.SafebooruBaseURL = srv.URL + "/empty"

	res, err := cs.SearchCharacters(ctx, catalog.CharacterSearchQuery{Query: "Walter"})
	if err != nil {
		t.Fatalf("SearchCharacters failed: %v", err)
	}
	if len(res.Characters) < 3 {
		t.Fatalf("expected merged results from Jikan, Kitsu, and Wikipedia, got %+v", res.Characters)
	}

	// Verify strict title-scoped search returns ONLY the character from that title + Jikan pictures.
	strictRes, err := cs.SearchCharacters(ctx, catalog.CharacterSearchQuery{
		Query: "Spike",
		MALID: 1,
		Title: "Cowboy Bebop",
	})
	if err != nil {
		t.Fatalf("strict SearchCharacters failed: %v", err)
	}
	if len(strictRes.Characters) != 1 || strictRes.Characters[0].Name != "Spike Spiegel" {
		t.Fatalf("expected only Spike Spiegel from Cowboy Bebop, got %+v", strictRes.Characters)
	}
	if len(strictRes.Characters[0].Avatars) < 2 {
		t.Fatalf("expected >= 2 avatars (cast + Jikan pictures) for Spike Spiegel, got %+v", strictRes.Characters[0].Avatars)
	}
}

func TestJutsuTVAndKodikSerialParsers(t *testing.T) {
	searchHTML := `
	<div class="krasik expand-link grid-items__item">
	  <div class="jutsutv-krasik__desc">
	    <a class="krasik__title expand-link__trg d-block" href="/667-o-moem-pererozhdenii-v-mech-2-sezon-e1.html">О моём перерождении в меч 2 сезон</a>
	  </div>
	</div>
	<div class="krasik expand-link grid-items__item">
	  <div class="jutsutv-krasik__desc">
	    <a class="krasik__title expand-link__trg d-block" href="/668-rezero-zhizn-s-nulja-v-alternativnom-mire-4.html">Re:Zero. Жизнь с нуля в альтернативном мире 4 сезон</a>
	  </div>
	</div>`
	cards := providers.ParseJutsuTVSearchHTML(searchHTML)
	if len(cards) != 2 || cards[0].ID != "667" || cards[0].Path != "/667-o-moem-pererozhdenii-v-mech-2-sezon-e1.html" ||
		cards[0].Title != "О моём перерождении в меч 2 сезон" || cards[1].ID != "668" {
		t.Fatalf("unexpected jutsu.tv search cards: %+v", cards)
	}

	animeHTML := `
	<div class="jutsutv-zfx__player tabs-block" id="zfx__player" data-player-anime-id="667"></div>
	<div class="jutsutv-zfx__original">Tensei shitara Ken deshita II</div>`
	playerID, originalTitle := providers.ParseJutsuTVAnimePage(animeHTML)
	if playerID != "667" || originalTitle != "Tensei shitara Ken deshita II" {
		t.Fatalf("unexpected jutsu.tv anime page: id=%q original=%q", playerID, originalTitle)
	}

	serialHTML := `
	<div class="serial-series-box"><select>
	  <option value="1" data-id="1672819" data-hash="9d438155136ff6eab595950b25e97d42" data-title="1 серия">1 серия</option>
	  <option value="2" data-id="1675494" data-hash="0aabe7f249488a525dbdddcaaa208ee8" data-title="2 серия">2 серия</option>
	</select></div>
	<div class="serial-translations-box"><select>
	  <option value="923" data-id="923" data-translation-type="voice" data-media-id="78325" data-media-hash="e7d07584d2fd7049c9c9e78f9731158b" data-media-type="serial" data-title="AnimeVost">AnimeVost (10 эп.)</option>
	</select></div>`
	translations := providers.ParseKodikSerialTranslations(serialHTML)
	if len(translations) != 1 || translations[0].MediaID != "78325" ||
		translations[0].MediaHash != "e7d07584d2fd7049c9c9e78f9731158b" || translations[0].Label != "AnimeVost" {
		t.Fatalf("unexpected Kodik translations: %+v", translations)
	}
	episodes := providers.ParseKodikSerialEpisodes(serialHTML)
	if len(episodes) != 2 || episodes[1].Number != "2" || episodes[1].ID != "1675494" ||
		episodes[1].Hash != "0aabe7f249488a525dbdddcaaa208ee8" {
		t.Fatalf("unexpected Kodik episodes: %+v", episodes)
	}
}

func TestAniDBCharacterEpisodesFilter(t *testing.T) {
	xmlData := `<anime id="23"><characters>
	<character id="10" type="main character in"><name>Лафиэль</name><episodes>1-3, 5</episodes></character>
	<character id="11" type="secondary cast in"><name>Джинто</name><episodes>1,2,4</episodes></character>
	<character id="12" type="secondary cast in"><name>Без эпизодов</name></character>
	</characters></anime>`
	eps := providers.ParseAniDBCharacterEpisodes([]byte(xmlData))
	if len(eps) != 2 || !eps["10"][2] || !eps["10"][3] || eps["10"][4] || !eps["11"][4] || eps["11"][3] {
		t.Fatalf("unexpected AniDB episode map: %+v", eps)
	}
	if _, ok := eps["12"]; ok {
		t.Fatalf("character without episode data must be absent: %+v", eps)
	}
}

func TestVideoSourcesInterleavedAcrossSites(t *testing.T) {
	clean := func(id, provider, site string, rank int) providers.RankedVideoCandidate {
		return providers.RankedVideoCandidate{Rank: rank, Source: catalog.OnlineVideoSource{
			ID: id, Provider: provider, SourceSite: site, StreamURL: "https://ex/" + id + ".mp4",
			StreamType: "mp4", IsOriginalAudio: true, SubtitleMode: "none", HasSubtitles: false,
		}}
	}
	candidates := []providers.RankedVideoCandidate{
		clean("ru-1", "ru_yummyanime", "ru.yummyani.me", 1),
		clean("ru-2", "ru_yummyanime", "ru.yummyani.me", 2),
		clean("ytv-1", "yummyanime_tv", "yummyanime.tv", 3),
		clean("ytv-2", "yummyanime_tv", "yummyanime.tv", 4),
		clean("anisub-1", "anisubtv", "anisub.tv", 5),
		clean("rutube-1", "rutube", "rutube.ru", 6),
		{Rank: 7, Source: catalog.OnlineVideoSource{
			ID: "ru-dub", Provider: "anilibria", SourceSite: "anilibria.top", StreamURL: "https://ex/dub.mp4",
			StreamType: "mp4", HasRussianDub: true,
		}},
	}
	got := providers.DedupeAndSortVideoSources(candidates)
	want := []string{"ru-1", "ytv-1", "ru-2", "ytv-2", "anisub-1", "rutube-1"}
	if len(got) != len(want) {
		t.Fatalf("expected %d sources, got %d: %+v", len(want), len(got), got)
	}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("interleaved order mismatch at %d: want %s, got %s (full: %+v)", i, id, got[i].ID, got)
		}
	}
}

func TestSubtitleSourcesAndQualityRanking(t *testing.T) {
	// 1. Metadata score rewards clean ASS from reputable sources over subtitle farms.
	ass := providers.SubtitleCandidateScore(catalog.SubtitleTrack{
		Format: "ASS", Filename: "Frieren E05 [SubsPlease] (RU).ass", Source: "Anime365 · ASS · SubsPlease",
	})
	farm := providers.SubtitleCandidateScore(catalog.SubtitleTrack{
		Format: "SRT", Filename: "Frieron.E05.srt", Source: "SubtitleCat · SRT",
	})
	if ass <= farm {
		t.Fatalf("expected reputable ASS score > farm SRT: ass=%v farm=%v", ass, farm)
	}
	if a, b := providers.SubtitleContentHash([]byte("  same cues\n")), providers.SubtitleContentHash([]byte("same cues")); a != b {
		t.Fatal("content hashes must ignore surrounding whitespace")
	}
	if !providers.IsAllowedSubtitleHost("api.subdl.com") || !providers.IsAllowedSubtitleHost("dl.subdl.com") {
		t.Fatal("SubDL hosts must be allowed for HTTPS subtitle downloads")
	}
	if providers.IsAllowedSubtitleHost("archive.org") {
		t.Fatal("archive.org must not be in subtitle allowlist")
	}

	// 2. SubDL discovery with mocked upstream.
	mock := &http.Client{Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
		var body string
		switch {
		case strings.Contains(r.URL.Host, "api.subdl.com"):
			body = `{"status":true,"subtitles":[{"release_name":"Sample Show S01E05","url":"/subtitle/1-2.zip","season":1,"episode":5,"unpack_files":[{"name":"Sample.Show.S01E05.ru.srt","language":"RU","format":"srt","url":"/subtitle/1-2/file1"},{"name":"Sample.Show.S01E05.en.ass","language":"EN","format":"ass","url":"/subtitle/1-2/file2"}]}]}`
		default:
			body = `[]`
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: r}, nil
	})}

	subTracks, err := providers.FetchSubDLSubtitles(context.Background(), mock, "test-key", "tt1234567", "Sample Show", 1, 5, false)
	if err != nil || len(subTracks) != 2 {
		t.Fatalf("expected 2 SubDL tracks, err=%v tracks=%+v", err, subTracks)
	}
	if !strings.HasPrefix(subTracks[0].Track().URL, "https://dl.subdl.com/subtitle/") {
		t.Fatalf("unexpected SubDL download URL: %s", subTracks[0].Track().URL)
	}
}

func TestStrictCharacterFilteringAndFanArt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/animes/46569/roles":
			_, _ = w.Write([]byte(`[
				{"roles":["Main"],"character":{"id":101,"name":"Gabimaru","russian":"Габимару","image":{"preview":"https://shikimori.io/g.jpg"}}},
				{"roles":["Supporting"],"character":{"id":102,"name":"Gabimaru no Haha","russian":"Мать Габимару","image":{"preview":"https://shikimori.io/mother.jpg"}}}
			]`))
		case r.URL.Path == "/api/characters/search":
			_, _ = w.Write([]byte(`[
				{"id":101,"name":"Gabimaru","russian":"Габимару","image":{"preview":"https://shikimori.io/g.jpg"}},
				{"id":999,"name":"Gabimaru Rikiya","russian":"Габимару Рикия","image":{"preview":"https://shikimori.io/rikiya.jpg"}}
			]`))
		case strings.HasPrefix(r.URL.Path, "/jikan/anime/46569/characters"):
			_, _ = w.Write([]byte(`{"data":[{"role":"Main","character":{"mal_id":16012,"name":"Gabimaru","images":{"jpg":{"image_url":"https://cdn.myanimelist.net/g.jpg"}}}}]}`))
		case strings.HasPrefix(r.URL.Path, "/jikan/characters/16012/pictures"):
			_, _ = w.Write([]byte(`{"data":[{"jpg":{"image_url":"https://cdn.myanimelist.net/g_pic.jpg"}}]}`))
		case r.URL.Path == "/danbooru/tags.json":
			_, _ = w.Write([]byte(`[
				{"name":"gabimaru","post_count":110,"is_deprecated":false},
				{"name":"gabimaru_(other_anime)","post_count":50,"is_deprecated":false}
			]`))
		case r.URL.Path == "/danbooru/posts.json":
			_, _ = w.Write([]byte(`[
				{"rating":"g","is_deleted":false,"is_flagged":false,"tag_count_character":1,"tag_string_character":"gabimaru","tag_string_copyright":"jigokuraku","large_file_url":"https://cdn.donmai.us/sample/gabimaru_valid.jpg"},
				{"rating":"q","is_deleted":false,"is_flagged":false,"tag_count_character":1,"tag_string_character":"gabimaru","tag_string_copyright":"jigokuraku","large_file_url":"https://cdn.donmai.us/sample/gabimaru_nsfw.jpg"},
				{"rating":"g","is_deleted":false,"is_flagged":false,"tag_count_character":2,"tag_string_character":"gabimaru sagiri","tag_string_copyright":"jigokuraku","large_file_url":"https://cdn.donmai.us/sample/gabimaru_group.jpg"},
				{"rating":"g","is_deleted":false,"is_flagged":false,"tag_count_character":1,"tag_string_character":"gabimaru","tag_string_copyright":"city_hunter","large_file_url":"https://cdn.donmai.us/sample/gabimaru_wrong_anime.jpg"}
			]`))
		case r.URL.Path == "/safebooru/index.php":
			_, _ = w.Write([]byte(`[
				{"rating":"general","tags":"1boy solo gabimaru jigokuraku","sample_url":"https://safebooru.org/samples/gabimaru_safe.jpg"},
				{"rating":"general","tags":"1boy solo gabimaru cyber_city_oedo_808","sample_url":"https://safebooru.org/samples/gabimaru_wrong.jpg"}
			]`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	cs := providers.NewCharacterSearchService(srv.Client())
	cs.ShikimoriBaseURL = srv.URL
	cs.JikanBaseURL = srv.URL + "/jikan"
	cs.KitsuBaseURL = srv.URL + "/empty"
	cs.DanbooruBaseURL = srv.URL + "/danbooru"
	cs.SafebooruBaseURL = srv.URL + "/safebooru"

	res, err := cs.SearchCharacters(context.Background(), catalog.CharacterSearchQuery{
		Query: "Gabimaru",
		MALID: 46569,
		Title: "Jigokuraku",
		Type:  "anime",
	})
	if err != nil {
		t.Fatalf("SearchCharacters failed: %v", err)
	}
	// Expect: 1 official character ("Габимару") + 2 fan-art sources (Danbooru, Safebooru).
	// Excluded: "Gabimaru no Haha", "Gabimaru Rikiya", wrong-anime/NSFW/group fan art.
	if len(res.Characters) != 3 {
		t.Fatalf("expected 3 results (official + Danbooru + Safebooru), got %d: %+v", len(res.Characters), res.Characters)
	}
	if res.Characters[0].Name != "Габимару" {
		t.Fatalf("expected first result to be Габимару, got %+v", res.Characters[0])
	}
	if res.Characters[1].Source != "Фан-арт · Danbooru" || len(res.Characters[1].Avatars) != 1 || res.Characters[1].Avatars[0] != "https://cdn.donmai.us/sample/gabimaru_valid.jpg" {
		t.Fatalf("unexpected Danbooru fan art result: %+v", res.Characters[1])
	}
	if res.Characters[2].Source != "Фан-арт · Safebooru" || len(res.Characters[2].Avatars) != 1 || res.Characters[2].Avatars[0] != "https://safebooru.org/samples/gabimaru_safe.jpg" {
		t.Fatalf("unexpected Safebooru fan art result: %+v", res.Characters[2])
	}
}

func TestSearchNyaaTorrServeEpisodes(t *testing.T) {
	nyaaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cat := r.URL.Query().Get("c")
		w.Header().Set("Content-Type", "application/xml")
		if cat == "1_4" {
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<rss xmlns:nyaa="https://nyaa.si/xmlns/nyaa" version="2.0">
  <channel>
    <item>
      <title>[AI-Raws] Sousou no Frieren (01-28) (BD 1920x1080)</title>
      <link>https://nyaa.si/download/1.torrent</link>
      <nyaa:infoHash>0123456789abcdef0123456789abcdef01234567</nyaa:infoHash>
      <nyaa:seeders>42</nyaa:seeders>
      <nyaa:size>12.4 GiB</nyaa:size>
      <nyaa:categoryId>1_4</nyaa:categoryId>
      <nyaa:trusted>Yes</nyaa:trusted>
    </item>
    <item>
      <title>[AniLibria] Sousou no Frieren - 03 (RUS DUB)</title>
      <link>https://nyaa.si/download/2.torrent</link>
      <nyaa:infoHash>fedcba9876543210fedcba9876543210fedcba98</nyaa:infoHash>
      <nyaa:seeders>99</nyaa:seeders>
      <nyaa:size>500 MiB</nyaa:size>
      <nyaa:categoryId>1_4</nyaa:categoryId>
    </item>
  </channel>
</rss>`))
			return
		}
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel></channel></rss>`))
	}))
	defer nyaaSrv.Close()

	prevBase := providers.NyaaBaseURLOverride
	providers.NyaaBaseURLOverride = nyaaSrv.URL
	defer func() { providers.NyaaBaseURLOverride = prevBase }()

	knabenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"hits": [
				{
					"title": "[SubsPlease] Sousou no Frieren - 05 (1080p) [1234ABCD].mkv",
					"hash": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
					"bytes": 1400000000,
					"seeders": 320,
					"cachedOrigin": "Nyaa.si",
					"category": "Anime / Subbed",
					"details": "https://nyaa.iss.ink/view/100",
					"virusDetection": 0.1
				},
				{
					"title": "Frieren.Crack.Setup.exe",
					"hash": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
					"bytes": 5000000,
					"seeders": 999,
					"category": "Anime / Raw",
					"virusDetection": 0.95
				}
			]
		}`))
	}))
	defer knabenSrv.Close()

	tcsvSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"torrents": [
				{
					"infohash": "cccccccccccccccccccccccccccccccccccccccc",
					"name": "[VCB-Studio] Sousou no Frieren [Ma10p_1080p]",
					"size_bytes": 10000000000,
					"seeders": 85
				},
				{
					"infohash": "dddddddddddddddddddddddddddddddddddddddd",
					"name": "Random Untrusted Torrent.zip",
					"size_bytes": 100000,
					"seeders": 500
				}
			]
		}`))
	}))
	defer tcsvSrv.Close()

	prevKnaben := providers.KnabenBaseURLOverride
	prevTCSV := providers.TorrentsCSVBaseURLOverride
	prevTT := providers.TokyoToshokanBaseURLOverride
	providers.KnabenBaseURLOverride = knabenSrv.URL
	providers.TorrentsCSVBaseURLOverride = tcsvSrv.URL
	providers.TokyoToshokanBaseURLOverride = "http://127.0.0.1:1"
	defer func() {
		providers.KnabenBaseURLOverride = prevKnaben
		providers.TorrentsCSVBaseURLOverride = prevTCSV
		providers.TokyoToshokanBaseURLOverride = prevTT
	}()

	tsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/echo":
			_, _ = w.Write([]byte("MatriX.134"))
		case "/torrents":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"file_stats": [
					{"id": 1, "path": "Frieren/NCOP01.mkv", "length": 80000000},
					{"id": 2, "path": "Frieren/Sousou no Frieren - 03 [BD 1080p].mkv", "length": 450000000},
					{"id": 3, "path": "Frieren/Sousou no Frieren - 04 [BD 1080p].mkv", "length": 460000000}
				]
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer tsSrv.Close()

	cands := providers.SearchNyaaTorrServeEpisodes(
		context.Background(),
		&http.Client{Timeout: 5 * time.Second},
		tsSrv.URL,
		[]string{"Sousou no Frieren"},
		"葬送のフリーレン",
		1,
		3,
		false,
	)
	if len(cands) != 1 {
		t.Fatalf("expected 1 clean Nyaa TorrServe candidate, got %d: %+v", len(cands), cands)
	}
	src := cands[0].Source
	if src.Provider != "nyaa_torrserve" || src.SourceSite != "nyaa.si" {
		t.Fatalf("unexpected provider/site: %+v", src)
	}
	if src.SubtitleMode != "none" || src.HasSubtitles || !src.IsOriginalAudio {
		t.Fatalf("expected clean original-audio no-sub source, got %+v", src)
	}
	if src.StreamType != "mkv" || !strings.Contains(src.StreamURL, "/api/proxy/torrserve?hash=0123456789abcdef0123456789abcdef01234567&index=2") {
		t.Fatalf("expected episode 03 index=2 stream URL, got %+v", src)
	}

	// Interactive search & file listing
	items, err := providers.SearchNyaaTorrentsInteractive(context.Background(), &http.Client{Timeout: 5 * time.Second}, "Frieren", "raw", true)
	if err != nil {
		t.Fatalf("SearchNyaaTorrentsInteractive failed: %v", err)
	}
	if len(items) != 1 || !items[0].IsCleanRaw || !items[0].Trusted || items[0].Category != "raw" {
		t.Fatalf("unexpected interactive torrent items: %+v", items)
	}
	files, hash, err := providers.ListTorrServeVideoFiles(context.Background(), &http.Client{Timeout: 5 * time.Second}, tsSrv.URL, items[0].Magnet)
	if err != nil {
		t.Fatalf("ListTorrServeVideoFiles failed: %v", err)
	}
	if hash != "0123456789abcdef0123456789abcdef01234567" || len(files) != 3 {
		t.Fatalf("unexpected file list (%s): %+v", hash, files)
	}

	multiItems, err := providers.SearchNyaaTorrentsInteractive(context.Background(), &http.Client{Timeout: 5 * time.Second}, "Frieren", "clean_web", false)
	if err != nil {
		t.Fatalf("multi-source SearchNyaaTorrentsInteractive failed: %v", err)
	}
	if len(multiItems) != 3 {
		t.Fatalf("expected 3 trusted items (nyaa + knaben + torrents-csv), got %d: %+v", len(multiItems), multiItems)
	}
}

func TestSeaDexAndTokyoToshokanAndConsumet(t *testing.T) {
	// 1. Mock AniList GraphQL + SeaDex PocketBase
	alSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"Media":{"id":154587}}}`))
	}))
	defer alSrv.Close()

	sdHash := "fedcba9876543210fedcba9876543210fedcba98"
	sdSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[{"alID":154587,"expand":{"trs":[{"infoHash":"` + sdHash + `","isBest":true,"dualAudio":true,"releaseGroup":"JySzE","tracker":"Nyaa"}]}}]}`))
	}))
	defer sdSrv.Close()

	oldAL := providers.AniListGraphQLURLOverride
	oldSD := providers.SeaDexBaseURLOverride
	providers.AniListGraphQLURLOverride = alSrv.URL
	providers.SeaDexBaseURLOverride = sdSrv.URL
	defer func() {
		providers.AniListGraphQLURLOverride = oldAL
		providers.SeaDexBaseURLOverride = oldSD
	}()

	rels, err := providers.FetchSeaDexReleasesByMAL(context.Background(), &http.Client{Timeout: 5 * time.Second}, 52991)
	if err != nil || len(rels) != 1 || rels[0].InfoHash != sdHash || !rels[0].IsBest {
		t.Fatalf("unexpected SeaDex releases: rels=%+v err=%v", rels, err)
	}

	// 2. Mock Tokyo Toshokan RSS (base32 BTIH magnet)
	ttSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel>
			<item>
				<category>Anime</category>
				<title>[SubsPlease] Frieren - 03 (1080p) [ABCDEF12].mkv</title>
				<link>https://nyaa.si/view/12345/torrent</link>
				<description><![CDATA[<a href="magnet:?xt=urn:btih:AEBAGBAFAYDQQCIKBMGA2DQPCAIREEYU">Magnet Link</a><br />Size: 1.4 GiB]]></description>
			</item>
		</channel></rss>`))
	}))
	defer ttSrv.Close()

	oldTT := providers.TokyoToshokanBaseURLOverride
	providers.TokyoToshokanBaseURLOverride = ttSrv.URL
	defer func() { providers.TokyoToshokanBaseURLOverride = oldTT }()

	ttItems, err := providers.SearchTokyoToshokanRSS(context.Background(), &http.Client{Timeout: 5 * time.Second}, "Frieren", false)
	if err != nil || len(ttItems) != 1 || ttItems[0].InfoHash != "0102030405060708090a0b0c0d0e0f1011121314" {
		t.Fatalf("unexpected TokyoToshokan items: items=%+v err=%v", ttItems, err)
	}

	// 3. Mock Consumet (/anime/zoro)
	consSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/anime/zoro/info"):
			_, _ = w.Write([]byte(`{"id":"frieren-1","title":"Sousou no Frieren","episodes":[{"id":"frieren-1$ep$3","number":3,"title":"Killing Magic"}]}`))
		case strings.HasPrefix(r.URL.Path, "/anime/zoro/watch"):
			_, _ = w.Write([]byte(`{"headers":{"Referer":"https://megacloud.tv/"},"sources":[{"url":"https://cdn.example/master.m3u8","isM3U8":true,"quality":"auto"}],"subtitles":[{"url":"https://cdn.example/ru.vtt","lang":"Russian"},{"url":"https://cdn.example/en.vtt","lang":"English"}]}`))
		default:
			_, _ = w.Write([]byte(`{"results":[{"id":"frieren-1","title":"Sousou no Frieren","sub":28}]}`))
		}
	}))
	defer consSrv.Close()

	cands := providers.SearchConsumetEpisodes(context.Background(), &http.Client{Timeout: 5 * time.Second}, consSrv.URL, []string{"Sousou no Frieren"}, 3)
	if len(cands) != 1 || cands[0].Source.Provider != "consumet" || cands[0].Source.StreamType != "hls" || cands[0].Source.SubtitleURL != "https://cdn.example/ru.vtt" {
		t.Fatalf("unexpected Consumet candidates: %+v", cands)
	}
}

func TestSubtitleVideoMatchingHelpers(t *testing.T) {
	if !providers.SubtitleTrackMatchesEpisode("[SubsPlease] Frieren - 03 (1080p).ass", 3) {
		t.Fatal("expected episode 3 filename to match episode 3")
	}
	if providers.SubtitleTrackMatchesEpisode("[SubsPlease] Frieren - 05 (1080p).ass", 3) {
		t.Fatal("expected episode 5 filename to be rejected for episode 3")
	}
	if !providers.SubtitleTrackMatchesEpisode("Frieren [Crunchyroll].ass", 3) {
		t.Fatal("expected filename without explicit episode number to pass")
	}

	shortASS := "Dialogue: 0,0:01:00.00,0:01:05.00,Default,,0,0,0,,Line 1\n"
	okASS := "Dialogue: 0,0:22:30.00,0:22:35.00,Default,,0,0,0,,Ending\n"
	longASS := "Dialogue: 0,0:44:00.00,0:44:05.00,Default,,0,0,0,,Too long\n"
	videoDurMs := int64(24 * 60 * 1000)

	if providers.SubtitleDurationMatches(shortASS, videoDurMs) {
		t.Fatal("expected 1m subtitle to be rejected for 24m video")
	}
	if !providers.SubtitleDurationMatches(okASS, videoDurMs) {
		t.Fatal("expected 22.5m subtitle to match 24m video")
	}
	if providers.SubtitleDurationMatches(longASS, videoDurMs) {
		t.Fatal("expected 44m subtitle to be rejected for 24m video")
	}
}

func TestPhoneticCharKeyAndTransliteration(t *testing.T) {
	pairs := [][2]string{
		{"Кваль", "Qual"},
		{"Фрирен", "Frieren"},
		{"Химмель", "Himmel"},
		{"Ферн", "Fern"},
		{"Штарк", "Stark"},
		{"Айзен", "Eisen"},
		{"Заин", "Sein"},
		{"Штольц", "Stolz"},
		{"shtolts", "Stolz"},
		{"Шварц", "Schwarz"},
	}
	for _, pair := range pairs {
		ka := catalog.PhoneticCharKey(pair[0])
		kb := catalog.PhoneticCharKey(pair[1])
		if ka == "" || ka != kb {
			t.Fatalf("expected PhoneticCharKey(%q)=%q to match PhoneticCharKey(%q)=%q", pair[0], ka, pair[1], kb)
		}
	}
	if tr := catalog.TransliterateCyrillicToLatin("Кваль"); tr != "kval" {
		t.Fatalf("expected transliteration 'kval', got %q", tr)
	}
}

func TestVideoQualityHelpersAndRutube(t *testing.T) {
	cases := []struct {
		raw  string
		want int
	}{
		{"1080p", 1080},
		{"720p", 720},
		{"480p", 480},
		{"360p", 360},
		{"1920x1080", 1080},
		{"1920x804", 1080},
		{"1280x720", 720},
		{"848x476", 480},
		{"640x480", 480},
		{"640x360", 360},
		{"4K UHD", 2160},
		{"HD", 0},
		{"MP4", 0},
		{"Anime (2023)", 0},
		{"Mobile Suit Gundam 0079", 0},
	}
	for _, tc := range cases {
		if got := providers.ParseVideoQualityHeight(tc.raw); got != tc.want {
			t.Fatalf("ParseVideoQualityHeight(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}

	if got := providers.EffectiveResolutionHeight(640, 480); got != 480 {
		t.Fatalf("expected 4:3 640x480 effective height 480, got %d", got)
	}
	if got := providers.EffectiveResolutionHeight(1920, 804); got != 1080 {
		t.Fatalf("expected 2.39:1 1920x804 effective height 1080, got %d", got)
	}
	if got := providers.EffectiveResolutionHeight(1280, 536); got != 720 {
		t.Fatalf("expected 2.39:1 1280x536 effective height 720, got %d", got)
	}

	filteredHD := providers.FilterPlayerJSQualities([]providers.PlayerJSQuality{
		{Quality: "360p", URL: "https://ex/360.mp4"},
		{Quality: "480p", URL: "https://ex/480.mp4"},
		{Quality: "720p", URL: "https://ex/720.mp4"},
		{Quality: "1080p", URL: "https://ex/1080.mp4"},
	})
	if len(filteredHD) != 2 || filteredHD[0].Quality != "1080p" || filteredHD[1].Quality != "720p" {
		t.Fatalf("expected only 1080p and 720p when HD exists, got %+v", filteredHD)
	}

	filteredOld := providers.FilterPlayerJSQualities([]providers.PlayerJSQuality{
		{Quality: "360p", URL: "https://ex/360.mp4"},
		{Quality: "480p", URL: "https://ex/480.mp4"},
	})
	if len(filteredOld) != 1 || filteredOld[0].Quality != "480p" {
		t.Fatalf("expected 480p fallback when no >=720p exists, got %+v", filteredOld)
	}

	filteredLow := providers.FilterPlayerJSQualities([]providers.PlayerJSQuality{
		{Quality: "360p", URL: "https://ex/360.mp4"},
		{Quality: "240p", URL: "https://ex/240.mp4"},
	})
	if len(filteredLow) != 0 {
		t.Fatalf("expected <480p-only streams to be dropped, got %+v", filteredLow)
	}

	collected := providers.CollectPlayerJSQualities([]providers.PlayerJSQuality{
		{Quality: "360p", URL: "https://ex/360.mp4"},
		{Quality: "480p", URL: "https://ex/480.mp4"},
		{Quality: "720p", URL: "https://ex/720.mp4"},
		{Quality: "1080p", URL: "https://ex/1080.mp4"},
		{Quality: "1080p", URL: "https://ex/1080-dup.mp4"},
	})
	if len(collected) != 3 || collected[0].Quality != "1080p" || collected[1].Quality != "720p" || collected[2].Quality != "480p" {
		t.Fatalf("expected CollectPlayerJSQualities [1080p, 720p, 480p], got %+v", collected)
	}

	rtHD := "https://bl.rutube.ru/route/abc.m3u8?guids=a_1920x1080_x,b_1280x720_x,c_848x476_x"
	if got := providers.ExtractMaxQualityFromRutubeURL(rtHD); got != "1080p" {
		t.Fatalf("expected Rutube max quality 1080p, got %q", got)
	}
	rtOld := "https://bl.rutube.ru/route/abc.m3u8?guids=a_640x480_x,b_640x360_x"
	if got := providers.ExtractMaxQualityFromRutubeURL(rtOld); got != "480p" {
		t.Fatalf("expected Rutube fallback quality 480p, got %q", got)
	}
}

func TestVideoQualitySortingAnd480pFallback(t *testing.T) {
	// 1. When >=720p exists, drop 360p and 480p and sort 1080p before 720p at equal provider priority.
	hdList := providers.DedupeAndSortVideoSources([]providers.RankedVideoCandidate{
		{Rank: 1, Source: catalog.OnlineVideoSource{ID: "s360", Provider: "ru_yummyanime", SourceSite: "ru.yummyani.me", StreamURL: "https://ex/360.m3u8", StreamType: "hls", Quality: "360p", IsOriginalAudio: true, SubtitleMode: "ru"}},
		{Rank: 2, Source: catalog.OnlineVideoSource{ID: "s480", Provider: "ru_yummyanime", SourceSite: "ru.yummyani.me", StreamURL: "https://ex/480.m3u8", StreamType: "hls", Quality: "480p", IsOriginalAudio: true, SubtitleMode: "ru"}},
		{Rank: 3, Source: catalog.OnlineVideoSource{ID: "s720-oldyummy", Provider: "kodik_yummy", SourceSite: "old.yummyani.me", StreamURL: "https://ex/720-old.m3u8", StreamType: "hls", Quality: "720p", IsOriginalAudio: true, SubtitleMode: "ru"}},
		{Rank: 4, Source: catalog.OnlineVideoSource{ID: "s720-ru", Provider: "ru_yummyanime", SourceSite: "ru.yummyani.me", StreamURL: "https://ex/720-ru.m3u8", StreamType: "hls", Quality: "720p", IsOriginalAudio: true, SubtitleMode: "ru"}},
		{Rank: 5, Source: catalog.OnlineVideoSource{ID: "s1080-ru", Provider: "ru_yummyanime", SourceSite: "ru.yummyani.me", StreamURL: "https://ex/1080-ru.mpd", StreamType: "hls", Quality: "1080p", IsOriginalAudio: true, SubtitleMode: "ru"}},
	})
	wantHD := []string{"s1080-ru", "s720-oldyummy", "s720-ru"}
	if len(hdList) != len(wantHD) {
		t.Fatalf("expected %d HD sources (360p/480p dropped), got %d: %+v", len(wantHD), len(hdList), hdList)
	}
	for i, w := range wantHD {
		if hdList[i].ID != w {
			t.Fatalf("HD order mismatch at %d: want %s, got %s (full: %+v)", i, w, hdList[i].ID, hdList)
		}
	}

	// 2. Old anime with only 480p + 360p keeps 480p and drops 360p.
	oldList := providers.DedupeAndSortVideoSources([]providers.RankedVideoCandidate{
		{Rank: 1, Source: catalog.OnlineVideoSource{ID: "s360", Provider: "ru_yummyanime", SourceSite: "ru.yummyani.me", StreamURL: "https://ex/360.m3u8", StreamType: "hls", Quality: "360p", IsOriginalAudio: true, SubtitleMode: "ru"}},
		{Rank: 2, Source: catalog.OnlineVideoSource{ID: "s480", Provider: "ru_yummyanime", SourceSite: "ru.yummyani.me", StreamURL: "https://ex/480.m3u8", StreamType: "hls", Quality: "480p", IsOriginalAudio: true, SubtitleMode: "ru"}},
	})
	if len(oldList) != 1 || oldList[0].ID != "s480" {
		t.Fatalf("expected 480p fallback preserved when no >=720p exists, got %+v", oldList)
	}

	// 3. Only <480p -> empty.
	lowOnly := providers.DedupeAndSortVideoSources([]providers.RankedVideoCandidate{
		{Rank: 1, Source: catalog.OnlineVideoSource{ID: "s360", Provider: "ru_yummyanime", SourceSite: "ru.yummyani.me", StreamURL: "https://ex/360.m3u8", StreamType: "hls", Quality: "360p", IsOriginalAudio: true, SubtitleMode: "ru"}},
	})
	if len(lowOnly) != 0 {
		t.Fatalf("expected empty list when only 360p exists, got %+v", lowOnly)
	}
}

func TestResolveKodikDirectHLSQualityPolicy(t *testing.T) {
	enc := func(raw string) string { return base64.StdEncoding.EncodeToString([]byte(raw)) }
	makeClient := func(ftorBody string) *http.Client {
		return &http.Client{
			Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
				body := ""
				switch r.URL.Path {
				case "/seria/1/hash/720p":
					body = `urlParams = '{"d":"kodikplayer.com","d_sign":"ds","pd":"ru.yummyani.me","pd_sign":"ps","ref":"https://ru.yummyani.me/","ref_sign":"rs"}'; vInfo.type = 'seria'; vInfo.id = '1'; vInfo.hash = 'hash';`
				case "/ftor":
					body = ftorBody
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: r}, nil
			}),
		}
	}

	// Prefers 1080p/720p over 480p/360p while collecting all >=480p variants.
	resHD := providers.ResolveKodikDirectHLS(
		context.Background(),
		makeClient(`{"links":{"360":[{"src":"`+enc("//kodik-cdn.com/360.m3u8")+`"}],"480":[{"src":"`+enc("//kodik-cdn.com/480.m3u8")+`"}],"720":[{"src":"`+enc("//kodik-cdn.com/720.m3u8")+`"}],"1080":[{"src":"`+enc("//kodik-cdn.com/1080.m3u8")+`"}]}}`),
		"https://kodikplayer.com/seria/1/hash/720p",
		"https://ru.yummyani.me/",
	)
	if resHD == nil || resHD.Quality != "1080p" {
		t.Fatalf("expected 1080p Kodik stream, got %+v", resHD)
	}
	if len(resHD.Qualities) != 3 || resHD.Qualities[0].Quality != "1080p" || resHD.Qualities[1].Quality != "720p" || resHD.Qualities[2].Quality != "480p" {
		t.Fatalf("expected Kodik Qualities [1080p, 720p, 480p] (excluding 360p), got %+v", resHD.Qualities)
	}

	// Falls back to 480p when no >=720p exists.
	res480 := providers.ResolveKodikDirectHLS(
		context.Background(),
		makeClient(`{"links":{"360":[{"src":"`+enc("//kodik-cdn.com/360.m3u8")+`"}],"480":[{"src":"`+enc("//kodik-cdn.com/480.m3u8")+`"}]}}`),
		"https://kodikplayer.com/seria/1/hash/720p",
		"https://ru.yummyani.me/",
	)
	if res480 == nil || res480.Quality != "480p" {
		t.Fatalf("expected 480p fallback Kodik stream, got %+v", res480)
	}

	// Rejects 360p-only streams.
	res360 := providers.ResolveKodikDirectHLS(
		context.Background(),
		makeClient(`{"links":{"360":[{"src":"`+enc("//kodik-cdn.com/360.m3u8")+`"}]}}`),
		"https://kodikplayer.com/seria/1/hash/720p",
		"https://ru.yummyani.me/",
	)
	if res360 != nil {
		t.Fatalf("expected nil when only 360p exists, got %+v", res360)
	}
}

func TestRuYummyAnimeCatalogAndVideoDiscovery(t *testing.T) {
	defaultCat := providers.NewYummyAnimeCatalog("", nil)
	if defaultCat.BaseURL != "https://ru.yummyani.me/api" {
		t.Fatalf("expected default YummyAnimeCatalog BaseURL https://ru.yummyani.me/api, got %q", defaultCat.BaseURL)
	}

	enc := func(raw string) string { return base64.StdEncoding.EncodeToString([]byte(raw)) }
	var mu sync.Mutex
	aksorQualityMode := "hd"

	client := &http.Client{
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			mode := aksorQualityMode
			mu.Unlock()
			var body string
			switch {
			case r.URL.Host == "ru.yummyani.me" && r.URL.Path == "/api/search":
				body = `{"response":[{"anime_id":10661,"title":"Провожающая в последний путь Фрирен","year":2023,"type":{"shortname":"ТВ"},"poster":{"big":"//static.yani.tv/posters/big/1.webp"},"rating":{"average":9.0},"other_titles":["Frieren: Beyond Journey's End","Sousou no Frieren","葬送のフリーレン"],"episodes":{"count":28},"remote_ids":{"myanimelist_id":52991}}]}`
			case r.URL.Host == "ru.yummyani.me" && r.URL.Path == "/api/anime/10661":
				body = `{"response":{"anime_id":10661,"title":"Провожающая в последний путь Фрирен","year":2023,"type":{"shortname":"ТВ"},"poster":{"fullsize":"//static.yani.tv/posters/full/1.jpg"},"rating":{"average":9.0},"other_titles":["Frieren: Beyond Journey's End","Sousou no Frieren","葬送のフリーレン"],"episodes":{"count":28},"remote_ids":{"myanimelist_id":52991}}}`
			case r.URL.Host == "ru.yummyani.me" && r.URL.Path == "/api/anime/10661/videos":
				body = `{"response":[
					{"number":"1","iframe_url":"https://player.aksor.tv/video/dubvideo1234","data":{"player":"Плеер Aksor","dubbing":"Озвучка AniLibria"}},
					{"number":"1","iframe_url":"https://player.aksor.tv/video/subvideo1234","data":{"player":"Плеер Aksor","dubbing":"Субтитры"}},
					{"number":"1","iframe_url":"//kodikplayer.com/season/94759/crhash/720p?episode=1","data":{"player":"Плеер Kodik","dubbing":"Субтитры Crunchyroll"}},
					{"number":"1","iframe_url":"//kodikplayer.com/season/94766/sdhash/720p?episode=1","data":{"player":"Плеер Kodik","dubbing":"Субтитры AniRise"}}
				]}`
			case r.URL.Host == "player.aksor.tv" && r.URL.Path == "/api/video/subvideo1234":
				if mode == "old480" {
					body = `{"studio_name":"subtitles","is_subtitle":true,"qualities":{"q480":"https://old.tut-video.net/static13/video/a10661/subtitles/01/480.mpd","q360":"https://old.tut-video.net/static13/video/a10661/subtitles/01/360.mpd"}}`
				} else {
					body = `{"studio_name":"subtitles","is_subtitle":true,"qualities":{"q1080":"https://old.tut-video.net/static13/video/a10661/subtitles/01/1080.mpd","q480":"https://old.tut-video.net/static13/video/a10661/subtitles/01/480.mpd"}}`
				}
			case r.URL.Host == "kodikplayer.com" && strings.Contains(r.URL.Path, "/crhash/"):
				body = `urlParams = '{"d":"kodikplayer.com","d_sign":"ds","pd":"ru.yummyani.me","pd_sign":"ps","ref":"https://ru.yummyani.me/","ref_sign":"rs"}'; vInfo.type = 'seria'; vInfo.id = '94759'; vInfo.hash = 'crhash';`
			case r.URL.Host == "kodikplayer.com" && strings.Contains(r.URL.Path, "/sdhash/"):
				body = `urlParams = '{"d":"kodikplayer.com","d_sign":"ds","pd":"ru.yummyani.me","pd_sign":"ps","ref":"https://ru.yummyani.me/","ref_sign":"rs"}'; vInfo.type = 'seria'; vInfo.id = '94766'; vInfo.hash = 'sdhash';`
			case r.URL.Host == "kodikplayer.com" && r.URL.Path == "/ftor":
				_ = r.ParseForm()
				if r.FormValue("id") == "94759" && mode != "old480" {
					body = `{"links":{"720":[{"src":"` + enc("//kodik-cdn.com/cr/720.m3u8") + `"}],"480":[{"src":"` + enc("//kodik-cdn.com/cr/480.m3u8") + `"}]}}`
				} else {
					body = `{"links":{"480":[{"src":"` + enc("//kodik-cdn.com/sd/480.m3u8") + `"}],"360":[{"src":"` + enc("//kodik-cdn.com/sd/360.m3u8") + `"}]}}`
				}
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: r}, nil
		}),
	}

	cat := providers.NewYummyAnimeCatalog("", client)
	items, err := cat.Search(context.Background(), catalog.SearchQuery{Query: "Frieren", Type: "anime", Limit: 5})
	if err != nil || len(items) != 1 {
		t.Fatalf("expected 1 YummyAnimeCatalog search item, err=%v items=%+v", err, items)
	}
	if items[0].EpisodesCount != 28 || items[0].TitleRomaji != "Sousou no Frieren" || items[0].TitleJa != "葬送のフリーレン" {
		t.Fatalf("unexpected YummyAnimeCatalog item enrichment: %+v", items[0])
	}
	det, err := cat.Details(context.Background(), "yummyanime:10661")
	if err != nil || det.Item.EpisodesCount != 28 || det.Item.Poster != "https://static.yani.tv/posters/full/1.jpg" {
		t.Fatalf("unexpected YummyAnimeCatalog details: err=%v det=%+v", err, det)
	}

	// HD mode: expects Aksor 1080p DASH->HLS + Kodik Crunchyroll 720p HLS; 480p Kodik & voice dubs dropped.
	resHD := providers.SearchRuYummyAnimeEpisodes(context.Background(), client, "Frieren", "Sousou no Frieren", "Фрирен", 52991, 1, 1, true, false)
	if len(resHD) != 2 {
		t.Fatalf("expected 2 HD ru.yummyani.me streams (Aksor 1080p + Kodik 720p, 480p dropped), got %d: %+v", len(resHD), resHD)
	}
	if resHD[0].PlayerTag != "Aksor" || resHD[0].Quality != "1080p" || resHD[0].Codec != "DASH→HLS" || resHD[0].StreamType != "hls" {
		t.Fatalf("unexpected Aksor result: %+v", resHD[0])
	}
	if len(resHD[0].Qualities) != 2 || resHD[0].Qualities[0].Quality != "1080p" || resHD[0].Qualities[1].Quality != "480p" {
		t.Fatalf("expected Aksor Qualities [1080p, 480p], got %+v", resHD[0].Qualities)
	}
	if resHD[1].PlayerTag != "Kodik" || resHD[1].Quality != "720p" || resHD[1].DubLabel != "Субтитры Crunchyroll" {
		t.Fatalf("unexpected Kodik result: %+v", resHD[1])
	}

	// Old anime mode (480p only): expects 480p streams to be preserved as fallback.
	mu.Lock()
	aksorQualityMode = "old480"
	mu.Unlock()
	resOld := providers.SearchRuYummyAnimeEpisodes(context.Background(), client, "Frieren", "Sousou no Frieren", "Фрирен", 52991, 1, 1, true, false)
	if len(resOld) == 0 || resOld[0].Quality != "480p" {
		t.Fatalf("expected 480p fallback preserved when no >=720p exists, got %+v", resOld)
	}
}

func TestNyaaQualityFloorAndFallback(t *testing.T) {
	if _, ok := providers.ScoreNyaaRawItem(providers.NyaaItem{
		Title: "[SubsPlease] Frieren - 03 (360p).mkv", InfoHash: strings.Repeat("a", 40), Seeders: 50,
	}, []string{"Frieren"}, "", 1, 3, false, false); ok {
		t.Fatal("expected 360p Nyaa release to be rejected")
	}
	sc1080, ok1080 := providers.ScoreNyaaRawItem(providers.NyaaItem{
		Title: "[SubsPlease] Frieren - 03 (1080p).mkv", InfoHash: strings.Repeat("b", 40), Seeders: 20,
	}, []string{"Frieren"}, "", 1, 3, false, false)
	sc720, ok720 := providers.ScoreNyaaRawItem(providers.NyaaItem{
		Title: "[SubsPlease] Frieren - 03 (720p).mkv", InfoHash: strings.Repeat("c", 40), Seeders: 20,
	}, []string{"Frieren"}, "", 1, 3, false, false)
	sc480, ok480 := providers.ScoreNyaaRawItem(providers.NyaaItem{
		Title: "[SubsPlease] Frieren - 03 (480p).mkv", InfoHash: strings.Repeat("d", 40), Seeders: 20,
	}, []string{"Frieren"}, "", 1, 3, false, false)
	if !ok1080 || !ok720 || !ok480 || sc1080 <= sc720 || sc720 <= sc480 {
		t.Fatalf("unexpected Nyaa quality scores: 1080=(%v,%d) 720=(%v,%d) 480=(%v,%d)", ok1080, sc1080, ok720, sc720, ok480, sc480)
	}

	rssMode := "hd"
	nyaaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		if rssMode == "old" {
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><rss xmlns:nyaa="https://nyaa.si/xmlns/nyaa" version="2.0"><channel>
				<item><title>[Raw] Old Anime - 01 (480p).mkv</title><nyaa:infoHash>` + strings.Repeat("1", 40) + `</nyaa:infoHash><nyaa:seeders>10</nyaa:seeders><nyaa:categoryId>1_4</nyaa:categoryId></item>
				<item><title>[Raw] Old Anime - 01 (360p).mkv</title><nyaa:infoHash>` + strings.Repeat("2", 40) + `</nyaa:infoHash><nyaa:seeders>99</nyaa:seeders><nyaa:categoryId>1_4</nyaa:categoryId></item>
			</channel></rss>`))
			return
		}
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><rss xmlns:nyaa="https://nyaa.si/xmlns/nyaa" version="2.0"><channel>
			<item><title>[Raw] New Anime - 01 (1080p).mkv</title><nyaa:infoHash>` + strings.Repeat("3", 40) + `</nyaa:infoHash><nyaa:seeders>25</nyaa:seeders><nyaa:categoryId>1_4</nyaa:categoryId></item>
			<item><title>[Raw] New Anime - 01 (720p).mkv</title><nyaa:infoHash>` + strings.Repeat("4", 40) + `</nyaa:infoHash><nyaa:seeders>15</nyaa:seeders><nyaa:categoryId>1_4</nyaa:categoryId></item>
			<item><title>[Raw] New Anime - 01 (480p).mkv</title><nyaa:infoHash>` + strings.Repeat("5", 40) + `</nyaa:infoHash><nyaa:seeders>90</nyaa:seeders><nyaa:categoryId>1_4</nyaa:categoryId></item>
			<item><title>[Raw] New Anime - 01 (360p).mkv</title><nyaa:infoHash>` + strings.Repeat("6", 40) + `</nyaa:infoHash><nyaa:seeders>99</nyaa:seeders><nyaa:categoryId>1_4</nyaa:categoryId></item>
		</channel></rss>`))
	}))
	defer nyaaSrv.Close()

	prevNyaa := providers.NyaaBaseURLOverride
	prevKnaben := providers.KnabenBaseURLOverride
	prevTCSV := providers.TorrentsCSVBaseURLOverride
	prevTT := providers.TokyoToshokanBaseURLOverride
	providers.NyaaBaseURLOverride = nyaaSrv.URL
	providers.KnabenBaseURLOverride = "http://127.0.0.1:1"
	providers.TorrentsCSVBaseURLOverride = "http://127.0.0.1:1"
	providers.TokyoToshokanBaseURLOverride = "http://127.0.0.1:1"
	defer func() {
		providers.NyaaBaseURLOverride = prevNyaa
		providers.KnabenBaseURLOverride = prevKnaben
		providers.TorrentsCSVBaseURLOverride = prevTCSV
		providers.TokyoToshokanBaseURLOverride = prevTT
	}()

	hdItems, err := providers.SearchNyaaTorrentsInteractive(context.Background(), &http.Client{Timeout: 5 * time.Second}, "New Anime", "raw", false)
	if err != nil || len(hdItems) != 2 || hdItems[0].Quality != "1080p" || hdItems[1].Quality != "720p" {
		t.Fatalf("expected only 1080p & 720p in interactive search, err=%v items=%+v", err, hdItems)
	}

	rssMode = "old"
	oldItems, err := providers.SearchNyaaTorrentsInteractive(context.Background(), &http.Client{Timeout: 5 * time.Second}, "Old Anime", "raw", false)
	if err != nil || len(oldItems) != 1 || oldItems[0].Quality != "480p" {
		t.Fatalf("expected 480p fallback (360p dropped) in interactive search, err=%v items=%+v", err, oldItems)
	}
}

func TestSequelAndSeasonEpisodeGuards(t *testing.T) {
	if !providers.HasUnexpectedSequelWords("[SubsPlease] Horimiya - Piece - 01 (1080p).mkv", []string{"Horimiya", "Хоримия"}) {
		t.Fatal("expected Horimiya - Piece - 01 to be flagged as unexpected sequel for Horimiya")
	}
	if providers.HasUnexpectedSequelWords("[SubsPlease] Horimiya - Piece - 01 (1080p).mkv", []string{"Horimiya: The Missing Pieces", "Horimiya - Piece"}) {
		t.Fatal("did not expect Horimiya - Piece - 01 to be rejected when target includes Piece")
	}
	if !providers.HasUnexpectedSequelWords("Horimiya The Missing Pieces S02E01.ass", []string{"Horimiya"}) {
		t.Fatal("expected The Missing Pieces to be rejected for base Horimiya")
	}

	sorted := providers.DedupeAndSortVideoSources([]providers.RankedVideoCandidate{
		{Source: catalog.OnlineVideoSource{ID: "cr-s1", Provider: "kodik", SourceSite: "kodik.info", SourceLabel: "Crunchyroll.Subtitles", Title: "Horimiya 1 серия", StreamType: "hls", Quality: "1080p", IsOriginalAudio: true, HasSubtitles: false, StreamURL: "https://kodik.info/s1.m3u8"}},
		{Source: catalog.OnlineVideoSource{ID: "seadex-1", Provider: "torrserve", SourceLabel: "SeaDex Best", SourceSite: "seadex.moe", Title: "Horimiya S01E01 1080p BD.mkv", StreamType: "mkv", Quality: "1080p", IsOriginalAudio: true, HasSubtitles: false, StreamURL: "https://nyaa.si/horimiya.mkv"}},
	})
	if len(sorted) != 2 {
		t.Fatalf("expected 2 sources, got %d: %+v", len(sorted), sorted)
	}
	if sorted[0].ID != "seadex-1" {
		t.Fatalf("expected SeaDex prioritized first, got %s", sorted[0].ID)
	}

	if providers.SubtitleTrackMatchesSeasonEpisode("Horimiya.S02E01.rus.srt", 1, 1) {
		t.Fatal("expected S02E01 rejected when expecting S01E01")
	}
	if !providers.SubtitleTrackMatchesSeasonEpisode("Horimiya.S01E01.rus.ass", 1, 1) {
		t.Fatal("expected S01E01 accepted for S01E01")
	}
	if providers.SubtitleTrackMatchesTitle("[SubsPlease] Horimiya - Piece - 01.ass", []string{"Horimiya"}) {
		t.Fatal("expected Horimiya - Piece subtitle rejected when target is Horimiya")
	}
}

func TestMergeAnimeCastPhoneticVsFamilySafety(t *testing.T) {
	alChars := []providers.AniListCharacterMeta{
		{ID: 101, FullName: "Toshirou Kamiya", Role: "Main", Gender: "male", Aliases: []string{"Toushirou Kamiya"}, Avatar: "https://al/kamiya.jpg"},
		{ID: 102, FullName: "Sagiri Yamada Asaemon", Role: "Main", Gender: "female"},
		{ID: 103, FullName: "Shion Yamada Asaemon", Role: "Supporting", Gender: "male"},
	}
	shikiChars := []catalog.CatalogCharacter{
		{ID: "s-kamiya", Name: "Тосиро Камия", Role: "Main", Aliases: []string{"Toshirou Kamiya"}, Avatar: "https://shiki/kamiya.jpg"},
		{ID: "s-mine", Name: "Минэ Яцука", Role: "Supporting"},
		{ID: "s-akira", Name: "Акира Яцука", Role: "Supporting"},
	}
	merged := providers.MergeAnimeCast(alChars, shikiChars, nil, nil, 20)
	if len(merged) != 5 {
		t.Fatalf("expected 5 distinct characters (Toshirou/Тосиро merged, family members & clan members separate), got %d: %+v", len(merged), merged)
	}
}

func TestFetchBestSubtitlesCastQualityAndRetryResilience(t *testing.T) {
	dubberASS := strings.Join([]string{
		"[Script Info]",
		"ScriptType: v4.00+",
		"[Events]",
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
		"Dialogue: 0,0:00:01.00,0:00:03.00,Default,Стакан,0,0,0,,Разве это растение живое и говорит со мной",
		"Dialogue: 0,0:00:04.00,0:00:06.00,Default,Гусь,0,0,0,,Давай скорее пойдём внутрь лаборатории",
		"Dialogue: 0,0:00:07.00,0:00:09.00,Default,Малевич,0,0,0,,Осторожно там может быть ловушка охраны",
		"Dialogue: 0,0:00:10.00,0:00:12.00,Default,Стакан,0,0,0,,Я всё проверю и потом расскажу ребятам",
	}, "\n")

	realCastASS := strings.Join([]string{
		"[Script Info]",
		"ScriptType: v4.00+",
		"[Events]",
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
		"Dialogue: 0,0:00:01.00,0:00:03.00,Default,Ё Кунибэ,0,0,0,,Меня зовут Ё Кунибэ и это моя работа",
		"Dialogue: 0,0:00:04.00,0:00:06.00,Default,Минэ Яцука,0,0,0,,Не умирай сейчас, нам ещё идти дальше",
		"Dialogue: 0,0:00:07.00,0:00:09.00,Default,Тоширо Камия,0,0,0,,Все документы готовы для комиссии города",
		"Dialogue: 0,0:00:10.00,0:00:12.00,Default,Ё Кунибэ,0,0,0,,Понял, выдвигаемся немедленно к выходу",
	}, "\n")

	mockClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			mk := func(code int, body string) *http.Response {
				return &http.Response{
					StatusCode: code,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(body)),
					Request:    r,
				}
			}
			if r.URL.Hostname() != "smotret-anime.com" && r.URL.Hostname() != "smotret-anime.co" {
				return mk(http.StatusNotFound, "not found"), nil
			}
			p := r.URL.Path
			switch {
			case p == "/api/series":
				return mk(http.StatusOK, `{"data":[{"id":9,"titles":{"en":"Fool Night","ru":"Ночь дурака"},"episodes":[{"id":901,"episodeInt":4,"episodeType":"preview"},{"id":902,"episodeInt":4,"episodeType":"tv"}]}]}`), nil
			case p == "/api/episodes/902":
				// 6 dead 404 translations first + dubber track + real-cast track.
				return mk(http.StatusOK, `{"data":{"translations":[
					{"id":101,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"Dead1"},
					{"id":102,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"Dead2"},
					{"id":103,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"Dead3"},
					{"id":104,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"Dead4"},
					{"id":105,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"Dead5"},
					{"id":106,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"Dead6"},
					{"id":201,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"AniLiberty"},
					{"id":202,"type":"subRu","typeKind":"sub","typeLang":"ru","height":720,"authorsSummary":"Sanae"}
				]}}`), nil
			case strings.Contains(p, "/episodeTranslations/201.ass"):
				return mk(http.StatusOK, dubberASS), nil
			case strings.Contains(p, "/episodeTranslations/202.ass"):
				return mk(http.StatusOK, realCastASS), nil
			default:
				return mk(http.StatusNotFound, "404"), nil
			}
		}),
	}

	svc := providers.NewSubtitleDiscoveryService(mockClient)
	res, err := svc.FetchBestSubtitles(context.Background(), catalog.SubtitleQuery{
		Title:     "Fool Night",
		TitleEn:   "Fool Night",
		TitleRu:   "Ночь дурака",
		Type:      "anime",
		MALID:     57335,
		Season:    1,
		Episode:   4,
		CastNames: []string{"Тосиро Камия", "Ё Кунибэ", "Минэ Яцука"},
	})
	if err != nil {
		t.Fatalf("expected FetchBestSubtitles to survive six 404s and pick valid track: %v", err)
	}
	if res.Primary == nil || !strings.Contains(string(res.PrimaryRaw), "Тоширо Камия") {
		t.Fatalf("expected real-cast track (202) to beat dubber-nickname track (201), got track=%+v body=%q", res.Primary, string(res.PrimaryRaw))
	}
}

func TestScoreSubtitleQualityWithCastRequiresCharacterSpeakers(t *testing.T) {
	plainSRT := strings.Join([]string{
		"1",
		"00:00:01,000 --> 00:00:03,000",
		"Привет, как твои дела сегодня вечером?",
		"",
		"2",
		"00:00:04,000 --> 00:00:06,000",
		"Всё отлично, пойдём скорее в кафе за углом.",
		"",
		"3",
		"00:00:07,000 --> 00:00:09,000",
		"Хорошо, я уже почти готов выходить из дома.",
	}, "\n")
	if got := providers.ScoreSubtitleQualityWithCast(plainSRT, "ru", []string{"Дэндзи", "Резе"}); got >= 0 {
		t.Fatalf("expected unattributed SRT to be rejected, got score %.2f", got)
	}

	attributedEN := strings.Join([]string{
		"[Script Info]",
		"ScriptType: v4.00+",
		"[Events]",
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
		"Dialogue: 0,0:00:01.00,0:00:03.00,Default,Denji,0,0,0,,Hey, are we going to the cafe?",
		"Dialogue: 0,0:00:04.00,0:00:06.00,Default,Reze,0,0,0,,Yes, let us hurry before it rains.",
		"Dialogue: 0,0:00:07.00,0:00:09.00,Default,Makima,0,0,0,,Be careful on your way back.",
	}, "\n")
	if got := providers.ScoreSubtitleQualityWithCast(attributedEN, "en", []string{"Denji", "Reze"}); got < 0 {
		t.Fatalf("expected attributed EN ASS to be accepted, got score %.2f", got)
	}
}

func TestFetchBestSubtitlesFallsBackToENWhenRUHasNoSpeakers(t *testing.T) {
	plainRU := strings.Join([]string{
		"1",
		"00:00:01,000 --> 00:00:03,000",
		"Привет, как твои дела сегодня вечером?",
		"",
		"2",
		"00:00:04,000 --> 00:00:06,000",
		"Всё отлично, пойдём скорее в кафе за углом.",
		"",
		"3",
		"00:00:07,000 --> 00:00:09,000",
		"Хорошо, я уже почти готов выходить из дома.",
	}, "\n")
	attributedEN := strings.Join([]string{
		"[Script Info]",
		"ScriptType: v4.00+",
		"[Events]",
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
		"Dialogue: 0,0:00:01.00,0:00:03.00,Default,Denji,0,0,0,,Hey, are we going to the cafe?",
		"Dialogue: 0,0:00:04.00,0:00:06.00,Default,Reze,0,0,0,,Yes, let us hurry before it rains.",
		"Dialogue: 0,0:00:07.00,0:00:09.00,Default,Makima,0,0,0,,Be careful on your way back.",
	}, "\n")

	mockClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			mk := func(code int, body string) *http.Response {
				return &http.Response{
					StatusCode: code,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(body)),
					Request:    r,
				}
			}
			if r.URL.Hostname() != "smotret-anime.com" && r.URL.Hostname() != "smotret-anime.co" {
				return mk(http.StatusNotFound, "not found"), nil
			}
			p := r.URL.Path
			switch {
			case p == "/api/series":
				return mk(http.StatusOK, `{"data":[{"id":9,"titles":{"en":"Chainsaw Man","ru":"Человек-бензопила"},"episodes":[{"id":902,"episodeInt":1,"episodeType":"tv"}]}]}`), nil
			case p == "/api/episodes/902":
				return mk(http.StatusOK, `{"data":{"translations":[
					{"id":301,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"PlainRU"},
					{"id":302,"type":"subEn","typeKind":"sub","typeLang":"en","height":1080,"authorsSummary":"Crunchyroll"}
				]}}`), nil
			case strings.Contains(p, "/episodeTranslations/301.ass"):
				return mk(http.StatusOK, plainRU), nil
			case strings.Contains(p, "/episodeTranslations/302.ass"):
				return mk(http.StatusOK, attributedEN), nil
			default:
				return mk(http.StatusNotFound, "404"), nil
			}
		}),
	}

	svc := providers.NewSubtitleDiscoveryService(mockClient)
	res, err := svc.FetchBestSubtitles(context.Background(), catalog.SubtitleQuery{
		Title:     "Chainsaw Man",
		TitleEn:   "Chainsaw Man",
		TitleRu:   "Человек-бензопила",
		Type:      "anime",
		MALID:     44511,
		Season:    1,
		Episode:   1,
		CastNames: []string{"Denji", "Reze", "Makima"},
	})
	if err != nil {
		t.Fatalf("expected EN attributed track fallback when RU has no speakers, got err: %v", err)
	}
	if res.PrimaryLang != "en" {
		t.Fatalf("expected primary_lang=en, got %q", res.PrimaryLang)
	}
}

func TestFetchAnimeToshoSubtitles(t *testing.T) {
	mockClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			if r.URL.Hostname() == "feed.animetosho.org" {
				body := `[{"title":"[SubsPlease] Chainsaw Man - 01 (1080p)","attachments":[{"url":"https://storage.animetosho.org/attach/001.ass","filename":"eng.ass"},{"url":"https://storage.animetosho.org/attach/002.ass.xz","filename":"eng.ass.xz"}]}]`
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(body)),
					Request:    r,
				}, nil
			}
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}),
	}
	tracks := providers.FetchAnimeToshoSubtitles(context.Background(), mockClient, "Chainsaw Man", "Человек-бензопила", 1, 1, false)
	if len(tracks) != 1 {
		t.Fatalf("expected 1 uncompressed .ass track from AnimeTosho, got %d (%+v)", len(tracks), tracks)
	}
}

func TestFetchBestSubtitlesPrioritizesCrunchyroll(t *testing.T) {
	makeASS := func(tag string) string {
		return strings.Join([]string{
			"[Script Info]",
			"ScriptType: v4.00+",
			"[Events]",
			"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
			"Dialogue: 0,0:00:01.00,0:00:03.00,Default,Дэндзи,0,0,0,,[" + tag + "] Пойдём скорее в город сегодня.",
			"Dialogue: 0,0:00:04.00,0:00:06.00,Default,Макима,0,0,0,,[" + tag + "] Хорошо, встретимся у станции.",
			"Dialogue: 0,0:00:07.00,0:00:09.00,Default,Пауэр,0,0,0,,[" + tag + "] Я тоже иду с вами, глупые люди!",
		}, "\n")
	}

	mockClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			mk := func(code int, body string) *http.Response {
				return &http.Response{
					StatusCode: code,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(body)),
					Request:    r,
				}
			}
			if r.URL.Hostname() != "smotret-anime.com" && r.URL.Hostname() != "smotret-anime.co" {
				return mk(http.StatusNotFound, "not found"), nil
			}
			p := r.URL.Path
			switch {
			case p == "/api/series":
				return mk(http.StatusOK, `{"data":[{"id":9,"titles":{"en":"Chainsaw Man","ru":"Человек-бензопила"},"episodes":[{"id":902,"episodeInt":1,"episodeType":"tv"}]}]}`), nil
			case p == "/api/episodes/902":
				return mk(http.StatusOK, `{"data":{"translations":[
					{"id":401,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"SovetRomantica"},
					{"id":402,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"Crunchyroll"}
				]}}`), nil
			case strings.Contains(p, "/episodeTranslations/401.ass"):
				return mk(http.StatusOK, makeASS("SR")), nil
			case strings.Contains(p, "/episodeTranslations/402.ass"):
				return mk(http.StatusOK, makeASS("CR")), nil
			default:
				return mk(http.StatusNotFound, "404"), nil
			}
		}),
	}

	svc := providers.NewSubtitleDiscoveryService(mockClient)
	res, err := svc.FetchBestSubtitles(context.Background(), catalog.SubtitleQuery{
		Title:     "Chainsaw Man",
		TitleEn:   "Chainsaw Man",
		TitleRu:   "Человек-бензопила",
		Type:      "anime",
		MALID:     44511,
		Season:    1,
		Episode:   1,
		CastNames: []string{"Дэндзи", "Макима", "Пауэр"},
	})
	if err != nil {
		t.Fatalf("expected FetchBestSubtitles to succeed, got %v", err)
	}
	if res.Primary == nil || !strings.Contains(string(res.PrimaryRaw), "[CR]") {
		t.Fatalf("expected Crunchyroll track to be selected, got %+v", res.Primary)
	}
}

func TestKinopoiskMirrorSearchAndStreamResolution(t *testing.T) {
	t.Setenv("DUBDESK_KINOPOISK_MIRRORS", "kinokino.win,ggpoisk.ru")
	t.Setenv("DUBDESK_KINOPOISK_MIRROR_API", "https://api.kp.test")

	if id, typ := providers.ParseKPMirrorID("https://www.kinopoisk.ru/series/12345/"); id != "12345" || typ != "series" {
		t.Fatalf("unexpected KP URL parse: id=%q type=%q", id, typ)
	}
	if id, _ := providers.ParseKPMirrorID("https://kinokino.win/film/778/"); id != "778" {
		t.Fatalf("unexpected mirror URL parse: %q", id)
	}
	if providers.RankKPMirrorTranslation("Оригинальный") != 0 || providers.RankKPMirrorTranslation("Субтитры") != 1 {
		t.Fatal("expected original/soft-sub translations to outrank dubs")
	}
	if providers.RankKPMirrorTranslation("Дублированный") < 90 || providers.RankKPMirrorTranslation("Русский. Многоголосый") < 90 {
		t.Fatal("expected Russian dubs to be excluded")
	}
	if providers.IsAllowedKPMirrorPlayerURL("https://api.datavex.ws/embed/movie/1") == "" {
		t.Fatal("expected datavex embed host to be allowed")
	}
	if providers.IsAllowedKPMirrorPlayerURL("https://evil.example/stream.m3u8") != "" {
		t.Fatal("arbitrary embed hosts must be rejected")
	}
	extracted := providers.ExtractKPMirrorMedia(`hls: "https:\/\/cdn.kp.test\/movie\/master.m3u8\u0026token=1", sub: "https://cdn.kp.test/movie/ru.vtt"`)
	if !strings.Contains(extracted.StreamURL, "master.m3u8") || extracted.StreamType != "hls" || len(extracted.SubtitleURL) != 1 {
		t.Fatalf("unexpected stream/subtitle extraction: %+v", extracted)
	}
	if nested := providers.ExtractKPMirrorMedia(`src: "https://cdn.kp.test/movie/5VQOVSFJ.mp4/master.m3u8?token=1"`); nested.StreamType != "hls" || !strings.HasSuffix(nested.StreamURL, "master.m3u8?token=1") {
		t.Fatalf("expected master.m3u8 to win over the .mp4 prefix: %+v", nested)
	}
	if code, _ := providers.KPMirrorSubtitleLang("https://cdn.kp.test/ru.vtt", "en"); code != "ru" {
		t.Fatalf("unexpected subtitle language: %q", code)
	}

	client := &http.Client{Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
		mk := func(code int, body string) *http.Response {
			return &http.Response{
				StatusCode: code,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
				Request:    r,
			}
		}
		if r.Method == http.MethodHead {
			return mk(http.StatusOK, ""), nil
		}
		if r.URL.Hostname() == "api.kp.test" && r.URL.Path == "/api/popular" {
			if r.URL.Query().Get("type") != "movie" {
				return mk(http.StatusOK, `{"data":{"items":[]}}`), nil
			}
			return mk(http.StatusOK, `{"data":{"items":[{"id":42,"type":"Movie","title":{"russian":"Матрица","original":"The Matrix"},"year":1999,"gallery":{"posterUrl":"https://img.kp.test/p.jpg"},"rating":{"kinopoisk":{"value":8.7}}}]}}`), nil
		}
		if r.URL.Hostname() == "api.kp.test" && r.URL.Path == "/api/players" {
			return mk(http.StatusOK, `{"data":[{"type":"Collaps","iframeUrl":"https://api.datavex.ws/embed/movie/1","translations":[{"id":93,"name":"Оригинальный","quality":"1080p","iframeUrl":"https://api.datavex.ws/embed/movie/1"},{"id":66,"name":"Дублированный","quality":"WEB-DL","iframeUrl":"https://api.datavex.ws/embed/movie/1"}]}]}`), nil
		}
		if r.URL.Hostname() == "api.datavex.ws" {
			return mk(http.StatusOK, `hls: "https://cdn.kp.test/movie/1080/master.m3u8", sub: "https://cdn.kp.test/movie/ru.vtt"`), nil
		}
		return mk(http.StatusNotFound, "404"), nil
	})}

	found := providers.SearchKinopoiskMirrors(context.Background(), client, "Матрица", 5)
	if len(found.Items) != 1 || found.Items[0].ID != "42" || found.Items[0].Score != "8.7" {
		t.Fatalf("unexpected mirror search result: %+v", found.Items)
	}
	if len(found.Mirrors) != 2 || found.Mirrors[0] != "kinokino.win" {
		t.Fatalf("unexpected mirror list: %+v", found.Mirrors)
	}
	streams := providers.ResolveKinopoiskMirrorStreams(context.Background(), client, found.Items[0], 0, 0)
	if len(streams.Sources) == 0 {
		t.Fatalf("expected clean original stream, statuses=%+v", streams.Statuses)
	}
	if !streams.Sources[0].IsOriginalAudio || !streams.Sources[0].ProxyRequired || streams.Sources[0].AudioType != "original" {
		t.Fatalf("expected original audio behind proxy, got %+v", streams.Sources[0])
	}
	if len(streams.Subtitles) != 1 || streams.Subtitles[0].Lang != "ru" {
		t.Fatalf("expected one RU subtitle file, got %+v", streams.Subtitles)
	}
}

func TestKinopoiskMirrorErrorDiagnosticsAreHumanReadable(t *testing.T) {
	t.Setenv("DUBDESK_KINOPOISK_MIRRORS", "kinokino.win")
	t.Setenv("DUBDESK_KINOPOISK_MIRROR_API", "https://api.kp.test")
	html404 := "<!DOCTYPE html><html lang=\"ru\"><head><title>404 Not Found</title></head><body>К сожалению, запрашиваемый контент не найден.</body></html>"
	client := &http.Client{Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
		mk := func(code int, body string) *http.Response {
			return &http.Response{
				StatusCode: code,
				Header:     http.Header{"Content-Type": []string{"text/html"}},
				Body:       io.NopCloser(strings.NewReader(body)),
				Request:    r,
			}
		}
		if r.Method == http.MethodHead {
			return mk(http.StatusOK, ""), nil
		}
		if r.URL.Hostname() == "api.kp.test" && r.URL.Path == "/api/players" {
			return mk(http.StatusOK, `{"data":[{"type":"Alloha","iframeUrl":"https://api.datavex.ws/embed/movie/1","translations":[{"id":93,"name":"Оригинальный","iframeUrl":"https://api.datavex.ws/embed/movie/1"},{"id":79,"name":"Субтитры","iframeUrl":"https://api.datavex.ws/embed/movie/1"}]}]}`), nil
		}
		return mk(http.StatusNotFound, html404), nil
	})}

	res := providers.ResolveKinopoiskMirrorStreams(context.Background(), client, providers.KPMirrorItem{
		ID: "5450038", Title: "Матрица", Type: "movie", Mirror: "kinokino.win",
	}, 0, 0)
	if len(res.Statuses) > 3 {
		t.Fatalf("expected duplicate player failures to collapse, got %+v", res.Statuses)
	}
	for _, st := range res.Statuses {
		if strings.Contains(st.Error, "<!DOCTYPE") || strings.Contains(st.Error, "<html") {
			t.Fatalf("raw HTML leaked into status: %q", st.Error)
		}
		if st.OK && st.Error != "" {
			t.Fatalf("unexpected error on OK status: %+v", st)
		}
	}
	found404 := false
	for _, st := range res.Statuses {
		if strings.Contains(st.Error, "404") {
			found404 = true
		}
	}
	if !found404 {
		t.Fatalf("expected a short 404 diagnostic, got %+v", res.Statuses)
	}

	search := providers.SearchKinopoiskMirrors(context.Background(), client, "5450038", 5)
	if len(search.Statuses) > 3 {
		t.Fatalf("expected deduped mirror statuses, got %+v", search.Statuses)
	}
}

func TestAnimeJoyMirrorsFallbackAndEnv(t *testing.T) {
	defaults := providers.AnimeJoyMirrorHosts()
	if len(defaults) < 4 || defaults[0] != "animejoy.ru" || defaults[1] != "animejoya.ru" {
		t.Fatalf("unexpected default AnimeJoy mirror hosts: %+v", defaults)
	}

	t.Setenv("DUBDESK_ANIMEJOY_MIRRORS", "https://animejoy.ru/, animejoya.ru, invalid, animejoya.ru, https://animejoy.su")
	custom := providers.AnimeJoyMirrorHosts()
	if len(custom) != 3 || custom[0] != "animejoy.ru" || custom[1] != "animejoya.ru" || custom[2] != "animejoy.su" {
		t.Fatalf("unexpected parsed AnimeJoy mirror hosts: %+v", custom)
	}

	client := &http.Client{Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
		mk := func(code int, body string) *http.Response {
			return &http.Response{
				StatusCode: code,
				Header:     http.Header{"Content-Type": []string{"text/html; charset=utf-8"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}
		}
		switch r.URL.Host {
		case "animejoy.ru":
			return nil, errors.New("connection refused")
		case "animejoya.ru":
			switch r.URL.Path {
			case "/index.php":
				return mk(http.StatusOK, `<h2 class="ntitle"><a href="/tv-serialy/5501-frieren.html">Провожающая в последний путь Фрирен [01 из 28]</a></h2>`), nil
			case "/engine/ajax/playlists.php":
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body: io.NopCloser(strings.NewReader(
						`{"success":true,"response":"<ul><li data-id=\"p1\">AllVideo</li></ul><ul><li data-id=\"p1\" data-file=\"[1080p]https://cdnjoyka.ru/frieren/1080.mp4,[720p]https://cdnjoyka.ru/frieren/720.mp4\">1 серия</li></ul>"}`,
					)),
				}, nil
			}
		}
		return mk(http.StatusNotFound, ""), nil
	})}

	results := providers.SearchAnimeJoyMirrorsEpisodes(context.Background(), client, "Frieren", "Sousou no Frieren", "Провожающая в последний путь Фрирен", 1, 1, true)
	if len(results) == 0 {
		t.Fatal("expected AnimeJoy mirror fallback to return results from animejoya.ru")
	}
	if results[0].SiteHost != "animejoya.ru" || results[0].URL != "https://cdnjoyka.ru/frieren/1080.mp4" {
		t.Fatalf("unexpected AnimeJoy mirror result: %+v", results[0])
	}
}

func TestHostRateGuardCooldownOn429(t *testing.T) {
	guard := providers.NewHostRateGuard()
	release, err := guard.Acquire(context.Background(), "https://api.jikan.moe/v4/anime")
	if err != nil {
		t.Fatalf("first acquire failed: %v", err)
	}
	hdr := make(http.Header)
	hdr.Set("Retry-After", "10")
	release(http.StatusTooManyRequests, hdr)

	if _, err := guard.Acquire(context.Background(), "https://api.jikan.moe/v4/characters"); err == nil || !strings.Contains(err.Error(), "rate-limited") {
		t.Fatalf("expected rate-limited cooldown error after 429 Retry-After: 10, got %v", err)
	}

	// Localhost/loopback must bypass external host rate limits.
	localRel, err := guard.Acquire(context.Background(), "http://127.0.0.1:8090/echo")
	if err != nil {
		t.Fatalf("expected loopback bypass, got %v", err)
	}
	localRel(http.StatusTooManyRequests, hdr)
}

func TestFetchAnime365SubtitlesMirrorRace(t *testing.T) {
	var hits atomic.Int32
	client := &http.Client{Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
		hits.Add(1)
		switch r.URL.Host {
		case "smotret-anime.com":
			<-r.Context().Done()
			return nil, r.Context().Err()
		case "smotret-anime.co":
			var body string
			if strings.Contains(r.URL.Path, "/api/series") {
				body = `{"data":[{"id":1,"titles":{"en":"Frieren"},"episodes":[{"id":101,"episodeInt":1,"episodeType":"tv"}]}]}`
			} else {
				body = `{"data":{"translations":[{"id":777,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"Crunchyroll"}]}}`
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		default:
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
	})}

	started := time.Now()
	tracks, err := providers.FetchAnime365Subtitles(context.Background(), client, "", 52991, 1)
	if err != nil || len(tracks) != 1 {
		t.Fatalf("expected mirror race to succeed with 1 track, err=%v tracks=%+v", err, tracks)
	}
	if time.Since(started) > 2*time.Second {
		t.Fatalf("expected mirror race to complete quickly, took %s", time.Since(started))
	}
}

func TestMetadataCacheSharedAcrossServices(t *testing.T) {
	var rolesCalls atomic.Int32
	client := &http.Client{Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Path, "/roles") {
			rolesCalls.Add(1)
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`[{"roles":["Main"],"character":{"id":10,"name":"Frieren","russian":"Фрирен","image":{}}}]`)),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusNotFound,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	})}

	mc := providers.NewMetadataCache()
	r1 := mc.FetchShikimoriAnimeRoles(context.Background(), client, "https://shikimori.io", 52991)
	r2 := mc.FetchShikimoriAnimeRoles(context.Background(), client, "https://shikimori.io", 52991)
	if len(r1) != 1 || len(r2) != 1 || rolesCalls.Load() != 1 {
		t.Fatalf("expected MetadataCache to serve second lookup with 1 HTTP call, got calls=%d r1=%d r2=%d", rolesCalls.Load(), len(r1), len(r2))
	}
}

func TestCharacterSearchSkipFanArt(t *testing.T) {
	var fanArtHits atomic.Int32
	client := &http.Client{Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Host, "danbooru") || strings.Contains(r.URL.Host, "safebooru") || strings.Contains(r.URL.Path, "/pictures") {
			fanArtHits.Add(1)
		}
		if strings.Contains(r.URL.Path, "/roles") {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`[{"roles":["Main"],"character":{"id":10,"name":"Frieren","russian":"Фрирен","image":{"original":"/system/char.jpg"}}}]`)),
			}, nil
		}
		if strings.Contains(r.URL.Host, "api.jikan.moe") && strings.Contains(r.URL.Path, "/characters") && r.URL.Query().Get("q") != "" {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"data":[{"mal_id":10,"name":"Frieren","images":{"jpg":{"image_url":"https://cdn.myanimelist.net/f.jpg"}}}]}`)),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{}`)),
		}, nil
	})}

	cs := providers.NewCharacterSearchService(client)
	cs.DanbooruBaseURL = "https://danbooru.donmai.us"
	cs.SafebooruBaseURL = "https://safebooru.org"
	_, err := cs.SearchCharacters(context.Background(), catalog.CharacterSearchQuery{
		Query:      "Frieren",
		MALID:      52991,
		Type:       "anime",
		Title:      "Frieren",
		SkipFanArt: true,
	})
	if err != nil {
		t.Fatalf("SearchCharacters SkipFanArt failed: %v", err)
	}
	if fanArtHits.Load() != 0 {
		t.Fatalf("expected 0 fan-art/pictures requests when SkipFanArt=true, got %d", fanArtHits.Load())
	}
}

func TestVideoDiscoveryWaitsForYummyAnimeDefault(t *testing.T) {
	client := &http.Client{Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
		okResp := func(body string) *http.Response {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"text/html; charset=utf-8"}},
				Body:       io.NopCloser(strings.NewReader(body)),
				Request:    r,
			}
		}
		switch {
		case r.URL.Host == "anisub.tv" && r.URL.Path == "/search":
			return okResp(`<div class="img-portfolio"><a href="/anime/frieren"><img alt="Frieren"></a><h3><a>Frieren</a></h3></div>`), nil
		case r.URL.Host == "anisub.tv" && strings.HasPrefix(r.URL.Path, "/anime/frieren"):
			return okResp(`<div data-episode="1" class="active"></div><script>file: "[1080p]https://anisub.watchflix.tech/frieren/1/1080.mp4"</script>`), nil
		case r.URL.Host == "ru.yummyani.me" && r.URL.Path == "/api/search":
			select {
			case <-time.After(150 * time.Millisecond):
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"response":[{"anime_id":10661,"title":"Фрирен","remote_ids":{"myanimelist_id":52991}}]}`)),
				Request:    r,
			}, nil
		case r.URL.Host == "ru.yummyani.me" && r.URL.Path == "/api/anime/10661/videos":
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"response":[{"number":"1","iframe_url":"https://player.aksor.tv/video/subvideo1234","data":{"player":"Плеер Aksor","dubbing":"Субтитры"}}]}`)),
				Request:    r,
			}, nil
		case r.URL.Host == "player.aksor.tv" && r.URL.Path == "/api/video/subvideo1234":
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"studio_name":"subtitles","is_subtitle":true,"qualities":{"q1080":"https://old.tut-video.net/static13/video/a10661/subtitles/01/1080.mpd"}}`)),
				Request:    r,
			}, nil
		default:
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		}
	})}

	svc := providers.NewVideoDiscoveryService(client, "https://anilibria.top/api/v1", "")
	svc.TorrServeURL = ""
	sources, _, err := svc.SearchVideos(context.Background(), catalog.VideoQuery{
		Title:       "Frieren",
		TitleEn:     "Frieren",
		TitleRu:     "Фрирен",
		TitleRomaji: "Sousou no Frieren",
		MALID:       52991,
		Season:      1,
		Episode:     1,
		Type:        "anime",
	})
	if err != nil {
		t.Fatalf("SearchVideos failed: %v", err)
	}
	if len(sources) < 2 {
		t.Fatalf("expected both ru_yummyanime and anisubtv sources, got %d: %+v", len(sources), sources)
	}
	if sources[0].Provider != "ru_yummyanime" || sources[0].SourceSite != "ru.yummyani.me" {
		t.Fatalf("expected ru_yummyanime as default first source, got %+v", sources[0])
	}
	sawAnisub := false
	for _, s := range sources[1:] {
		if s.Provider == "anisubtv" {
			sawAnisub = true
			break
		}
	}
	if !sawAnisub {
		t.Fatalf("expected anisubtv retained after ru_yummyanime, got %+v", sources)
	}
}

func TestFrierenExactIDPreservationAndTrack05(t *testing.T) {
	ruASS := strings.Join([]string{
		"[Script Info]",
		"ScriptType: v4.00+",
		"[Events]",
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
		"Dialogue: 0,0:00:01.00,0:00:03.00,Default,Штарк,0,0,0,,Так это был след от ваших тренировок?",
		"Dialogue: 0,0:00:04.00,0:00:06.00,Default,Фрирен,0,0,0,,Да, он тренировался здесь каждый день.",
		"Dialogue: 0,0:00:07.00,0:00:09.00,Default,Ферн,0,0,0,,Это действительно впечатляющая сила.",
	}, "\n")
	enASS := strings.Join([]string{
		"[Script Info]",
		"ScriptType: v4.00+",
		"[Events]",
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
		"Dialogue: 0,0:00:01.00,0:00:03.00,Default,STARK,0,0,0,,So this fissure was left by your training?",
		"Dialogue: 0,0:00:04.00,0:00:06.00,Default,FRIEREN,0,0,0,,Yes, he trained here every single day.",
		"Dialogue: 0,0:00:07.00,0:00:09.00,Default,FERN,0,0,0,,That is truly incredible strength.",
	}, "\n")

	if providers.HasUnexpectedSequelWords("Sousou_no_Frieren_[S01E06]_[AniLibria_TV]_[WEBRip_1080p_HEVC]_Track05.ass", []string{"Sousou no Frieren"}) {
		t.Fatal("Track05 must be stripped as a tech token and not flagged as a sequel word")
	}

	mockClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			mk := func(code int, body string) *http.Response {
				return &http.Response{
					StatusCode: code,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(body)),
					Request:    r,
				}
			}
			switch r.URL.Hostname() {
			case "smotret-anime.co", "smotret-anime.com":
				switch {
				case r.URL.Path == "/api/series":
					return mk(http.StatusOK, `{"data":[{"id":30414,"myAnimeListId":52991,"titles":{"ru":"Провожающая в последний путь Фрирен","romaji":"Sousou no Frieren","en":"Frieren: Beyond Journey's End"},"episodes":[{"id":313150,"episodeInt":6,"episodeType":"tv"}]}]}`), nil
				case r.URL.Path == "/api/episodes/313150":
					return mk(http.StatusOK, `{"data":{"translations":[
						{"id":5526729,"type":"subRu","typeKind":"sub","typeLang":"ru","qualityType":"bd","priority":114111,"height":1080,"authorsSummary":"Crunchyroll"},
						{"id":4848079,"type":"subEn","typeKind":"sub","typeLang":"en","qualityType":"tv","priority":113900,"height":1080,"authorsSummary":"Crunchyroll"}
					]}}`), nil
				case strings.Contains(r.URL.Path, "/episodeTranslations/5526729.ass"):
					return mk(http.StatusOK, ruASS), nil
				case strings.Contains(r.URL.Path, "/episodeTranslations/4848079.ass"):
					return mk(http.StatusOK, enASS), nil
				}
			case "rest.opensubtitles.org":
				if strings.Contains(r.URL.Path, "sublanguageid-rus") {
					return mk(http.StatusOK, `[{"IDSubtitleFile":"1958330169","SubFileName":"Sousou_no_Frieren_[S01E06]_[AniLibria_TV]_[WEBRip_1080p_HEVC]_Track05.ass","SubFormat":"ssa","SubDownloadsCnt":"90","SubDownloadLink":"https://dl.opensubtitles.org/en/download/src-api/vrf-1/filead/1958330169.gz","ISO639":"ru","SubLanguageID":"rus","SeriesSeason":"1","SeriesEpisode":"6","MovieName":"Frieren: Beyond Journey's End"}]`), nil
				}
				return mk(http.StatusOK, `[{"IDSubtitleFile":"1961381580","SubFileName":"Frieren.Beyond.Journey's.End.2023.S01E06.006.The.Hero.of.the.Village.CR.WEBDL1080p.srt","SubFormat":"srt","SubDownloadsCnt":"5818","SubDownloadLink":"https://dl.opensubtitles.org/en/download/src-api/vrf-2/filead/1961381580.gz","ISO639":"en","SubLanguageID":"eng","SeriesSeason":"1","SeriesEpisode":"6","MovieName":"Frieren: Beyond Journey's End"}]`), nil
			case "subs5.strem.io":
				if strings.HasSuffix(r.URL.Path, "/1958330169") {
					return mk(http.StatusOK, ruASS), nil
				}
				return mk(http.StatusOK, enASS), nil
			}
			return mk(http.StatusNotFound, ""), nil
		}),
	}

	svc := providers.NewSubtitleDiscoveryService(mockClient)
	q := catalog.SubtitleQuery{
		Title:     "Sousou no Frieren",
		TitleEn:   "Sousou no Frieren",
		TitleRu:   "Провожающая в последний путь Фрирен",
		IMDbID:    "tt22248376",
		Type:      "anime",
		MALID:     52991,
		Season:    1,
		Episode:   6,
		CastNames: []string{"Штарк", "Фрирен", "Ферн", "Stark", "Frieren", "Fern"},
	}
	tracks, _ := svc.SearchExtraSubtitles(context.Background(), q)
	var sawA365RU, sawA365EN, sawOSASS bool
	for _, tr := range tracks {
		if tr.ID == "a365-5526729" {
			sawA365RU = true
		}
		if tr.ID == "a365-4848079" {
			sawA365EN = true
		}
		if strings.Contains(tr.Filename, "Track05.ass") && strings.Contains(tr.URL, "subs5.strem.io/en/download/subencoding-stremio-utf8/src-api/file/1958330169") {
			sawOSASS = true
		}
	}
	if !sawA365RU || !sawA365EN || !sawOSASS {
		t.Fatalf("expected Anime365 RU/EN and rewritten OpenSubtitles ASS to survive filtering (a365RU=%v a365EN=%v osASS=%v), got %+v", sawA365RU, sawA365EN, sawOSASS, tracks)
	}

	res, err := svc.FetchBestSubtitles(context.Background(), q)
	if err != nil {
		t.Fatalf("FetchBestSubtitles failed: %v", err)
	}
	if res.PrimaryLang != "ru" || res.SecondaryLang != "en" || res.Primary == nil || res.Secondary == nil {
		t.Fatalf("expected RU primary + EN secondary, got primary=%q secondary=%q", res.PrimaryLang, res.SecondaryLang)
	}
}

func TestAnime365MirrorCacheNotPoisonedOnEpisodeFailure(t *testing.T) {
	var ruEpHits atomic.Int32
	mockClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			mk := func(code int, body string) *http.Response {
				return &http.Response{
					StatusCode: code,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(body)),
					Request:    r,
				}
			}
			host := r.URL.Hostname()
			if r.URL.Path == "/api/series" && (host == "smotret-anime.ru" || host == "smotret-anime.co") {
				return mk(http.StatusOK, `{"data":[{"id":30414,"myAnimeListId":52991,"titles":{"en":"Frieren: Beyond Journey's End"},"episodes":[{"id":101,"episodeInt":1,"episodeType":"tv"},{"id":106,"episodeInt":6,"episodeType":"tv"}]}]}`), nil
			}
			if host == "smotret-anime.ru" && strings.HasPrefix(r.URL.Path, "/api/episodes/") {
				ruEpHits.Add(1)
				return mk(http.StatusInternalServerError, `{"error":"broken"}`), nil
			}
			if host == "smotret-anime.co" && strings.HasPrefix(r.URL.Path, "/api/episodes/") {
				return mk(http.StatusOK, `{"data":{"translations":[{"id":777,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"Crunchyroll"}]}}`), nil
			}
			return mk(http.StatusNotFound, ""), nil
		}),
	}

	svc := providers.NewSubtitleDiscoveryService(mockClient)
	tr1, _ := svc.SearchExtraSubtitles(context.Background(), catalog.SubtitleQuery{
		TitleEn: "Frieren: Beyond Journey's End", Type: "anime", MALID: 52991, Season: 1, Episode: 1,
	})
	if len(tr1) == 0 {
		t.Fatal("expected ep 1 tracks from healthy smotret-anime.co")
	}
	tr6, _ := svc.SearchExtraSubtitles(context.Background(), catalog.SubtitleQuery{
		TitleEn: "Frieren: Beyond Journey's End", Type: "anime", MALID: 52991, Season: 1, Episode: 6,
	})
	if len(tr6) == 0 || tr6[0].ID != "a365-777" {
		t.Fatalf("expected ep 6 tracks from healthy smotret-anime.co, got %+v", tr6)
	}
	if ruEpHits.Load() > 1 {
		t.Fatalf("expected broken smotret-anime.ru not to be cached as primary mirror (hits=%d)", ruEpHits.Load())
	}
}

func TestAnime365TitleSearchFallbackWithoutMALID(t *testing.T) {
	mockClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			mk := func(code int, body string) *http.Response {
				return &http.Response{
					StatusCode: code,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(body)),
					Request:    r,
				}
			}
			if r.URL.Hostname() == "smotret-anime.co" {
				switch r.URL.Path {
				case "/api/series":
					if r.URL.Query().Get("query") != "" {
						return mk(http.StatusOK, `{"data":[
							{"id":35064,"myAnimeListId":56885,"titles":{"en":"Frieren Mini Anime","romaji":"Sousou no Frieren Mini Anime"},"episodes":[{"id":906,"episodeInt":6,"episodeType":"ona"}]},
							{"id":37673,"myAnimeListId":59978,"titles":{"en":"Frieren: Beyond Journey's End Season 2","romaji":"Sousou no Frieren 2nd Season"},"episodes":[{"id":806,"episodeInt":6,"episodeType":"tv"}]},
							{"id":30414,"myAnimeListId":52991,"titles":{"en":"Frieren: Beyond Journey's End","romaji":"Sousou no Frieren","ru":"Провожающая в последний путь Фрирен"},"episodes":[{"id":313150,"episodeInt":6,"episodeType":"tv"}]}
						]}`), nil
					}
				case "/api/episodes/313150":
					return mk(http.StatusOK, `{"data":{"translations":[{"id":5526729,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"Crunchyroll"}]}}`), nil
				}
			}
			return mk(http.StatusNotFound, ""), nil
		}),
	}

	svc := providers.NewSubtitleDiscoveryService(mockClient)
	tracks, _ := svc.SearchExtraSubtitles(context.Background(), catalog.SubtitleQuery{
		Title:   "Sousou no Frieren",
		TitleEn: "Sousou no Frieren",
		TitleRu: "Провожающая в последний путь Фрирен",
		Type:    "anime",
		MALID:   0,
		Season:  1,
		Episode: 6,
	})
	found := false
	for _, tr := range tracks {
		if tr.ID == "a365-5526729" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected title-search fallback to pick S1 TV series (ep 313150), got %+v", tracks)
	}
}

func TestOpenSubtitlesLoginWallRejectedAndRewrittenToSubs5(t *testing.T) {
	loginStub := "1\n00:00:00,001 --> 04:00:00,000\nIn order to continue OpenSubtitles.org\nsubtitles service you need to Log In\n"
	if providers.LooksLikeValidSubtitleText(loginStub) {
		t.Fatal("expected OpenSubtitles login-nag stub to be rejected")
	}

	mockClient := &http.Client{
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			if r.URL.Hostname() == "rest.opensubtitles.org" {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`[{"IDSubtitleFile":"1958330169","SubFileName":"Frieren.S01E06.ass","ISO639":"ru","SubFormat":"ass","SubDownloadLink":"https://dl.opensubtitles.org/en/download/src-api/vrf-1/filead/1958330169.gz","SubDownloadsCnt":"90","SeriesSeason":"1","SeriesEpisode":"6"}]`)),
					Request:    r,
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"subtitles":[]}`)),
				Request:    r,
			}, nil
		}),
	}
	osProv := providers.NewOpenSubtitles("https://rest.opensubtitles.org", "https://opensubtitles-v3.strem.io", mockClient)
	tracks, err := osProv.Subtitles(context.Background(), catalog.SubtitleQuery{
		Title: "Frieren", Type: "anime", Season: 1, Episode: 6,
	})
	if err != nil || len(tracks) != 1 {
		t.Fatalf("expected 1 REST track, err=%v tracks=%+v", err, tracks)
	}
	want := "https://subs5.strem.io/en/download/subencoding-stremio-utf8/src-api/file/1958330169"
	if tracks[0].URL != want {
		t.Fatalf("expected rewritten subs5 URL %q, got %q", want, tracks[0].URL)
	}
}

func TestFetchBestSubtitlesDoesNotStopAfterFiveUnattributedTracks(t *testing.T) {
	plainRU := strings.Join([]string{
		"1",
		"00:00:01,000 --> 00:00:03,000",
		"Привет, сегодня хорошая погода для прогулки.",
		"",
		"2",
		"00:00:04,000 --> 00:00:06,000",
		"Давай пойдём дальше по этой дороге в деревню.",
		"",
		"3",
		"00:00:07,000 --> 00:00:09,000",
		"Там нас уже ждут друзья и вкусный ужин.",
	}, "\n")
	attributedASS := strings.Join([]string{
		"[Script Info]",
		"ScriptType: v4.00+",
		"[Events]",
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
		"Dialogue: 0,0:00:01.00,0:00:03.00,Default,Штарк,0,0,0,,Привет, сегодня хорошая погода для прогулки.",
		"Dialogue: 0,0:00:04.00,0:00:06.00,Default,Фрирен,0,0,0,,Давай пойдём дальше по этой дороге в деревню.",
		"Dialogue: 0,0:00:07.00,0:00:09.00,Default,Ферн,0,0,0,,Там нас уже ждут друзья и вкусный ужин.",
	}, "\n")

	mockClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			mk := func(code int, body string) *http.Response {
				return &http.Response{
					StatusCode: code,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(body)),
					Request:    r,
				}
			}
			if r.URL.Hostname() == "smotret-anime.co" || r.URL.Hostname() == "smotret-anime.com" {
				switch {
				case r.URL.Path == "/api/series":
					return mk(http.StatusOK, `{"data":[{"id":30414,"myAnimeListId":52991,"titles":{"en":"Frieren: Beyond Journey's End"},"episodes":[{"id":313150,"episodeInt":6,"episodeType":"tv"}]}]}`), nil
				case r.URL.Path == "/api/episodes/313150":
					return mk(http.StatusOK, `{"data":{"translations":[
						{"id":601,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"Crunchyroll"},
						{"id":602,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"Crunchyroll"},
						{"id":603,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"Crunchyroll"},
						{"id":604,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"Crunchyroll"},
						{"id":605,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"Crunchyroll"},
						{"id":606,"type":"subRu","typeKind":"sub","typeLang":"ru","height":1080,"authorsSummary":"Crunchyroll"},
						{"id":607,"type":"subRu","typeKind":"sub","typeLang":"ru","height":720,"authorsSummary":"Fansub"}
					]}}`), nil
				case strings.Contains(r.URL.Path, "/episodeTranslations/607.ass"):
					return mk(http.StatusOK, attributedASS), nil
				case strings.Contains(r.URL.Path, "/episodeTranslations/60"):
					// Slight unique suffix so content hashes differ across the 6 plain tracks.
					return mk(http.StatusOK, plainRU+"\n\n4\n00:00:10,000 --> 00:00:11,000\nМетка "+r.URL.Path+"\n"), nil
				}
			}
			return mk(http.StatusNotFound, ""), nil
		}),
	}

	svc := providers.NewSubtitleDiscoveryService(mockClient)
	res, err := svc.FetchBestSubtitles(context.Background(), catalog.SubtitleQuery{
		TitleEn:   "Frieren: Beyond Journey's End",
		Type:      "anime",
		MALID:     52991,
		Season:    1,
		Episode:   6,
		CastNames: []string{"Штарк", "Фрирен", "Ферн"},
	})
	if err != nil {
		t.Fatalf("expected FetchBestSubtitles to scan past 6 unattributed tracks and pick 607: %v", err)
	}
	if res.Primary == nil || res.Primary.ID != "a365-607" {
		t.Fatalf("expected track a365-607, got %+v", res.Primary)
	}
}

func TestSubf2mEpisodeZipAndYIFYSubtitlesReferer(t *testing.T) {
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f1, _ := zw.Create("Frieren.S01E01.srt")
	_, _ = f1.Write([]byte("1\n00:00:01,000 --> 00:00:03,000\nEPISODE_ONE_CONTENT\n"))
	f6, _ := zw.Create("Frieren.S01E06.ass")
	_, _ = f6.Write([]byte("[Script Info]\n[Events]\nDialogue: 0,0:00:01.00,0:00:03.00,Default,Stark,0,0,0,,EPISODE_SIX_CONTENT\n"))
	_ = zw.Close()

	var sawYifyReferer string
	mockClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			mk := func(code int, body []byte) *http.Response {
				return &http.Response{
					StatusCode: code,
					Header:     make(http.Header),
					Body:       io.NopCloser(bytes.NewReader(body)),
					Request:    r,
				}
			}
			switch r.URL.Hostname() {
			case "subf2m.co":
				switch r.URL.Path {
				case "/subtitles/searchbytitle":
					return mk(http.StatusOK, []byte(`<a href="/subtitles/sousou-no-frieren">Sousou no Frieren (Frieren: Beyond Journey&#39;s End)</a>`)), nil
				case "/subtitles/sousou-no-frieren/russian":
					return mk(http.StatusOK, []byte(`<ul></ul>`)), nil
				case "/subtitles/sousou-no-frieren/english":
					return mk(http.StatusOK, []byte(`<li class='item '><div class='col-info'><ul class='scrolllist'><li>Frieren.S01.Complete.WEB-DL</li></ul></div><a class='download icon-download' href='/subtitles/sousou-no-frieren/english/3193323'></a></li>`)), nil
				case "/subtitles/sousou-no-frieren/english/3193323/download":
					return mk(http.StatusOK, zipBuf.Bytes()), nil
				}
			case "yifysubtitles.ch":
				if r.URL.Path == "/movie-imdb/tt0133093" {
					return mk(http.StatusOK, []byte(`<table><tr data-id="119129"><td><span class="label label-success">12</span></td><td><span class="sub-lang">Russian</span></td><td><a href="/subtitles/the-matrix-1999-russian-yify-119129"><span class="text-muted">subtitle</span> The.Matrix.1999.1080p.BluRay</a></td></tr></table>`)), nil
				}
				if r.URL.Path == "/subtitle/the-matrix-1999-russian-yify-119129.zip" {
					sawYifyReferer = r.Header.Get("Referer")
					return mk(http.StatusOK, zipBuf.Bytes()), nil
				}
			}
			return mk(http.StatusNotFound, nil), nil
		}),
	}

	sfTracks, err := providers.FetchSubf2mSubtitles(context.Background(), mockClient, "https://subf2m.co", []string{"Frieren: Beyond Journey's End"}, 1, 6, false)
	if err != nil || len(sfTracks) != 1 || sfTracks[0].Track().URL != "https://subf2m.co/subtitles/sousou-no-frieren/english/3193323/download" {
		t.Fatalf("unexpected Subf2m result: err=%v tracks=%+v", err, sfTracks)
	}
	extracted, err := providers.DownloadOnlineSubtitleForEpisode(context.Background(), mockClient, sfTracks[0].Track().URL, 1, 6)
	if err != nil || !strings.Contains(string(extracted), "EPISODE_SIX_CONTENT") {
		t.Fatalf("expected episode 6 .ass extraction from season pack ZIP, err=%v body=%q", err, string(extracted))
	}

	yfTracks, err := providers.FetchYIFYSubtitles(context.Background(), mockClient, "https://yifysubtitles.ch", "tt0133093", "The Matrix")
	if err != nil || len(yfTracks) != 1 || yfTracks[0].Track().Lang != "ru" {
		t.Fatalf("unexpected YIFYSubtitles result: err=%v tracks=%+v", err, yfTracks)
	}
	if _, err := providers.DownloadOnlineSubtitleForEpisode(context.Background(), mockClient, yfTracks[0].Track().URL, 0, 0); err != nil {
		t.Fatalf("YIFY download failed: %v", err)
	}
	if sawYifyReferer != "https://yifysubtitles.ch/" {
		t.Fatalf("expected YIFY Referer header, got %q", sawYifyReferer)
	}
}

func TestShikimoriRecommendationsBBCodeScoreAndJikanFallback(t *testing.T) {
	windows := []catalog.SeasonWindow{
		{Key: "summer_2026", Label: "Лето 2026", Year: 2026, Name: "summer"},
		{Key: "spring_2026", Label: "Весна 2026", Year: 2026, Name: "spring"},
		{Key: "winter_2026", Label: "Зима 2026", Year: 2026, Name: "winter"},
	}

	shikiClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			mk := func(body string) *http.Response {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(body)),
					Request:    r,
				}
			}
			switch {
			case r.URL.Path == "/api/animes" && r.URL.Query().Get("season") != "":
				return mk(`[
					{"id":61316,"name":"Re:Zero 4","russian":"Re:Zero 4","score":"8.490000000","status":"released","kind":"tv","episodes":19,"aired_on":"2026-04-08","released_on":"2026-09-30","image":{"original":"/system/animes/61316.jpg"}},
					{"id":100,"name":"Short Special","russian":"Короткий","score":"8.1","status":"released","kind":"tv","episodes":2,"aired_on":"2026-05-01","released_on":"2026-05-08","image":{"original":"/system/animes/100.jpg"}},
					{"id":101,"name":"Still Airing","russian":"Онгоинг","score":"8.5","status":"ongoing","kind":"tv","episodes":12,"aired_on":"2026-07-01","released_on":"2026-09-20","image":{"original":"/system/animes/101.jpg"}},
					{"id":102,"name":"Future Release","russian":"Будущий","score":"8.2","status":"released","kind":"tv","episodes":12,"aired_on":"2026-07-01","released_on":"2099-01-01","image":{"original":"/system/animes/102.jpg"}},
					{"id":62340,"name":"Snapped Winter","russian":"Зимний","score":"8.7","status":"released","kind":"tv","episodes":12,"aired_on":"2025-12-28","released_on":"2026-03-20","image":{"original":"/system/animes/62340.jpg"}}
				]`), nil
			case r.URL.Path == "/api/animes/61316":
				return mk(`{"id":61316,"name":"Re:Zero 4","russian":"Re:Zero 4","score":"9.04000000","episodes":19,"duration":25,"aired_on":"2026-04-08","description":"История про [character=118735]Субару Нацуки[/character] и [b]друзей[/b].","image":{"original":"/system/animes/61316.jpg"}}`), nil
			case r.URL.Path == "/api/animes/61316/roles":
				return mk(`[]`), nil
			}
			return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}),
	}

	shiki := providers.NewShikimori("https://shikimori.io", shikiClient)
	items, err := shiki.RecentCompletedAnime(context.Background(), windows, 12)
	if err != nil {
		t.Fatalf("RecentCompletedAnime error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 filtered completed series, got %d: %+v", len(items), items)
	}
	if items[0].Score != "8.49" || items[0].SeasonKey != "spring_2026" || items[0].SeasonLabel != "Весна 2026" {
		t.Fatalf("unexpected first item normalization: %+v", items[0])
	}
	if items[1].Score != "8.70" || items[1].SeasonKey != "winter_2026" || items[1].SeasonLabel != "Зима 2026" {
		t.Fatalf("expected late-Dec premiere snapped to winter_2026, got %+v", items[1])
	}

	det, err := shiki.Details(context.Background(), "61316")
	if err != nil {
		t.Fatalf("Details error: %v", err)
	}
	if strings.Contains(det.Item.Synopsis, "[character") || strings.Contains(det.Item.Synopsis, "[b]") {
		t.Fatalf("expected BBCode stripped from synopsis, got %q", det.Item.Synopsis)
	}
	if !strings.Contains(det.Item.Synopsis, "Субару Нацуки") || det.Item.Score != "9.04" {
		t.Fatalf("unexpected cleaned details: score=%q synopsis=%q", det.Item.Score, det.Item.Synopsis)
	}

	// Verify Jikan fallback when Shikimori fails.
	failShiki := providers.NewShikimori("https://shikimori.io", &http.Client{
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}),
	})
	jikan := providers.NewJikan("https://api.jikan.moe/v4", &http.Client{
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			body := `{"data":[{"mal_id":59978,"title":"Frieren 2","title_english":"Frieren S2","year":2026,"episodes":10,"status":"Finished Airing","score":8.83,"members":500000,"aired":{"to":"2026-03-27T00:00:00+00:00"},"images":{"jpg":{"large_image_url":"https://cdn.myanimelist.net/images/frieren2.jpg"}}}]}`
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
				Request:    r,
			}, nil
		}),
	})
	recSvc := providers.NewSeasonalRecommender(failShiki, jikan)
	fb, err := recSvc.RecentCompletedAnime(context.Background(), windows[:1], 10)
	if err != nil || len(fb) != 1 || fb[0].Provider != "jikan" || fb[0].Score != "8.83" {
		t.Fatalf("expected Jikan fallback result, err=%v items=%+v", err, fb)
	}
}

func TestResolveAniZipMappingSkipsNonNumericSpecialKeys(t *testing.T) {
	client := &http.Client{
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			body := `{
				"titles": {"en": "Re:Zero 4"},
				"mappings": {"mal_id": 61316, "anidb_id": 19242},
				"episodes": {
					"1": {"episodeNumber": 1, "title": {"en": "Ep One"}},
					"19": {"episodeNumber": 19, "title": {"en": "Hero"}},
					"S1": {"episodeNumber": 89, "title": {"en": "Special 89"}},
					"C1": {"episodeNumber": 95, "title": {"en": "Credit"}}
				}
			}`
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
				Request:    r,
			}, nil
		}),
	}
	mp := providers.ResolveAniZipMapping(context.Background(), client, 61316, 0)
	if mp == nil || len(mp.Episodes) != 2 {
		t.Fatalf("expected only 2 numeric episodes (special keys skipped), got %+v", mp)
	}
	for _, ep := range mp.Episodes {
		if ep.Number > 19 {
			t.Fatalf("special episode leaked into numeric episode list: %+v", ep)
		}
	}
}
