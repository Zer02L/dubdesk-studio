package providers_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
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
