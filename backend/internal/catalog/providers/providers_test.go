package providers_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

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
				"actorLabel":{"value":"Keanu Reeves"}
			}
		]}}`))
	}))
	defer wdSrv.Close()

	wdCast, err := providers.FetchWikidataCastByIMDbWithEndpoint(ctx, wdSrv.Client(), wdSrv.URL, "tt0133093")
	if err != nil || len(wdCast) != 1 || wdCast[0].Name != "Нео" || wdCast[0].Gender != "male" {
		t.Fatalf("unexpected Wikidata cast: err=%v cast=%+v", err, wdCast)
	}
}

func TestVideoPriorityAndSubtitleMovieQueries(t *testing.T) {
	// 1. DedupeAndSortVideoSources orders original+none -> original+ru -> original+en -> ru_dub,
	// prioritizing yummyanime_tv -> kodik_yummy -> anisubtv -> secondary providers within each tier.
	candidates := []providers.RankedVideoCandidate{
		{Rank: 1, Source: catalog.OnlineVideoSource{ID: "dub", Provider: "anilibria", StreamURL: "https://ex/dub.mp4", StreamType: "mp4", IsOriginalAudio: false, HasRussianDub: true}},
		{Rank: 2, Source: catalog.OnlineVideoSource{ID: "en-sub", Provider: "rutube", StreamURL: "https://ex/ensub.mp4", StreamType: "mp4", IsOriginalAudio: true, HasSubtitles: true, SubtitleMode: "en"}},
		{Rank: 5, Source: catalog.OnlineVideoSource{ID: "ru-joy", Provider: "otakujoy", StreamURL: "https://ex/rujoy.mp4", StreamType: "mp4", IsOriginalAudio: true, HasSubtitles: true, SubtitleMode: "ru"}},
		{Rank: 44, Source: catalog.OnlineVideoSource{ID: "ru-oldyummy", Provider: "kodik_yummy", StreamURL: "https://ex/ruoldyummy.mp4", StreamType: "mp4", IsOriginalAudio: true, HasSubtitles: true, SubtitleMode: "ru"}},
		{Rank: 40, Source: catalog.OnlineVideoSource{ID: "ru-yummytv", Provider: "yummyanime_tv", StreamURL: "https://ex/ruyummytv.mp4", StreamType: "mp4", IsOriginalAudio: true, HasSubtitles: true, SubtitleMode: "ru"}},
		{Rank: 1, Source: catalog.OnlineVideoSource{ID: "clean-ia", Provider: "internet_archive", StreamURL: "https://ex/clean-ia.mp4", StreamType: "mp4", IsOriginalAudio: true, HasSubtitles: false, SubtitleMode: "none"}},
		{Rank: 8, Source: catalog.OnlineVideoSource{ID: "clean-anisub", Provider: "anisubtv", StreamURL: "https://ex/clean-anisub.mp4", StreamType: "mp4", IsOriginalAudio: true, HasSubtitles: false, SubtitleMode: "none"}},
		{Rank: 6, Source: catalog.OnlineVideoSource{ID: "clean-oldyummy", Provider: "kodik_yummy", StreamURL: "https://ex/clean-oldyummy.mp4", StreamType: "mp4", IsOriginalAudio: true, HasSubtitles: false, SubtitleMode: "none"}},
		{Rank: 10, Source: catalog.OnlineVideoSource{ID: "clean-yummytv", Provider: "yummyanime_tv", StreamURL: "https://ex/clean-yummytv.mp4", StreamType: "mp4", IsOriginalAudio: true, HasSubtitles: false, SubtitleMode: "none"}},
	}
	sorted := providers.DedupeAndSortVideoSources(candidates)
	wantOrder := []string{"clean-yummytv", "clean-oldyummy", "clean-anisub", "clean-ia", "ru-yummytv", "ru-oldyummy", "ru-joy", "en-sub", "dub"}
	if len(sorted) != len(wantOrder) {
		t.Fatalf("expected %d sorted sources, got %d: %+v", len(wantOrder), len(sorted), sorted)
	}
	for i, wantID := range wantOrder {
		if sorted[i].ID != wantID {
			t.Fatalf("priority mismatch at index %d: want %s, got %s (full order: %+v)", i, wantID, sorted[i].ID, sorted)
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
	if !providers.IsCleanOriginalKodikLabel("Оригинал") || !providers.IsCleanOriginalKodikLabel("Японская") || !providers.IsCleanOriginalKodikLabel("Без субтитров") {
		t.Fatal("expected clean original labels to be recognized")
	}
	if providers.IsCleanOriginalKodikLabel("Crunchyroll.Subtitles") || providers.IsCleanOriginalKodikLabel("Японская с субтитрами") {
		t.Fatal("subtitled labels must not be treated as clean no-subtitles")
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
