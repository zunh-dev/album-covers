package tidal

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/zunh-dev/album-covers/internal/catalog"
	"github.com/zunh-dev/album-covers/internal/credentials"
	"github.com/zunh-dev/album-covers/internal/httpclient"
	"github.com/zunh-dev/album-covers/internal/providers"
)

const (
	mockBase     = "https://mock.test"
	testBearer   = "Bearer test-tidal-token"
	testAccept   = "application/vnd.api+json"
	page2PathQry = "/v2/artists/4242/relationships/albums?countryCode=US&page%5Bcursor%5D=page2&include=albums.coverArt,albums.usageRules"
)

type handlerTransport struct {
	handler http.Handler
}

func (t handlerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	t.handler.ServeHTTP(rec, req)
	return rec.Result(), nil
}

func loadFixture(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join("..", "..", "..", "testdata", "fixtures", "tidal", name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	return string(data)
}

func mockEndpoints() providers.Endpoints {
	return providers.Endpoints{
		TokenURL: mockBase + "/v1/oauth2/token",
		APIBase:  mockBase + "/v2",
	}
}

func testCredentials() credentials.Credentials {
	return credentials.Credentials{ClientID: "id", ClientSecret: "secret"}
}

func newTestClient(handler http.Handler, observer httpclient.RetryObserver) *httpclient.Client {
	retry := httpclient.DefaultRetryPolicy()
	retry.Backoff = 0
	return httpclient.New(catalog.ServiceTidal, retry, observer, httpclient.WithTransport(handlerTransport{handler: handler}))
}

func writeBody(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	if _, err := w.Write([]byte(body)); err != nil {
		t.Errorf("write mock response: %v", err)
	}
}

func TestReadsAlbumsAndCoversFromArtistDocumentAndLaterPages(t *testing.T) {
	t.Parallel()

	token := loadFixture(t, "token.json")
	artist := loadFixture(t, "artist.json")
	page2 := loadFixture(t, "albums-page-2.json")

	var hits atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.RequestURI() {
		case "/v1/oauth2/token":
			writeBody(t, w, token)
		case "/v2/artists/4242?countryCode=US&include=albums.coverArt,albums.usageRules":
			if r.Header.Get("Authorization") != testBearer || r.Header.Get("Accept") != testAccept {
				t.Errorf("bad headers: %+v", r.Header)
			}
			writeBody(t, w, artist)
		case page2PathQry:
			if r.Header.Get("Authorization") != testBearer || r.Header.Get("Accept") != testAccept {
				t.Errorf("bad headers: %+v", r.Header)
			}
			writeBody(t, w, page2)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.RequestURI())
			w.WriteHeader(http.StatusNotImplemented)
		}
	})

	cat, err := FetchCatalog(t.Context(), newTestClient(handler, nil), mockEndpoints(), testCredentials(), providers.Query{
		ArtistID: "4242",
		Country:  "US",
		Include:  catalog.IncludeAlbums,
	})
	if err != nil {
		t.Fatalf("FetchCatalog: %v", err)
	}
	if hits.Load() != 3 {
		t.Fatalf("hits = %d, want 3", hits.Load())
	}
	if cat.Service != catalog.ServiceTidal || cat.Artist.Name != "The Test Pilots" || cat.Artist.URL != "https://tidal.com/artist/4242/u" {
		t.Fatalf("unexpected artist: %+v", cat.Artist)
	}

	// Albums only, in `data` order (not `included` order). 1007 has empty subscription rules and is skipped.
	ids := make([]string, len(cat.Releases))
	titles := make([]string, len(cat.Releases))
	for i, r := range cat.Releases {
		ids[i] = r.ID
		titles[i] = r.Title
	}
	if diff := cmp.Diff([]string{"1001", "1002", "1003", "1006"}, ids); diff != "" {
		t.Fatalf("ids mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"First Light", "Night Drive (Deluxe Edition)", "Live at the Roundhouse", "First Light"}, titles); diff != "" {
		t.Fatalf("titles mismatch (-want +got):\n%s", diff)
	}

	firstLight := cat.Releases[0]
	if firstLight.ReleaseDate != "2015-04-10" || firstLight.ReleaseType != catalog.ReleaseAlbum ||
		firstLight.URL != "https://tidal.com/album/1001/u" || len(firstLight.Images) != 2 ||
		firstLight.Images[1].URL != "https://resources.tidal.com/images/first/light/1280x1280.jpg" ||
		firstLight.Images[1].Width == nil || *firstLight.Images[1].Width != 1280 ||
		firstLight.Formats != (catalog.Formats{Lossless: true}) {
		t.Fatalf("unexpected firstLight: %+v", firstLight)
	}

	hiresCopy := cat.Releases[3]
	if hiresCopy.URL != "https://tidal.com/album/1006/u" || hiresCopy.Formats != (catalog.Formats{Lossless: true, HiRes: true}) {
		t.Fatalf("unexpected hiresCopy: %+v", hiresCopy)
	}

	// Animated cover is skipped; only the still image remains.
	roundhouse := cat.Releases[2]
	if len(roundhouse.Images) != 1 || roundhouse.Images[0].URL != "https://resources.tidal.com/images/roundhouse/1280x1280.jpg" {
		t.Fatalf("unexpected roundhouse images: %+v", roundhouse.Images)
	}
}

func TestKeepsEPsAndSinglesWhenAsked(t *testing.T) {
	t.Parallel()

	token := loadFixture(t, "token.json")
	artist := loadFixture(t, "artist.json")
	page2 := loadFixture(t, "albums-page-2.json")

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/v1/oauth2/token":
			writeBody(t, w, token)
		case "/v2/artists/4242?countryCode=DE&include=albums.coverArt,albums.usageRules":
			writeBody(t, w, artist)
		case page2PathQry:
			writeBody(t, w, page2)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.RequestURI())
			w.WriteHeader(http.StatusNotImplemented)
		}
	})

	cat, err := FetchCatalog(t.Context(), newTestClient(handler, nil), mockEndpoints(), testCredentials(), providers.Query{
		ArtistID: "4242",
		Country:  "DE",
		Include:  catalog.IncludeAll,
	})
	if err != nil {
		t.Fatalf("FetchCatalog: %v", err)
	}

	gotTypes := make([]catalog.ReleaseType, len(cat.Releases))
	for i, r := range cat.Releases {
		gotTypes[i] = r.ReleaseType
	}
	wantTypes := []catalog.ReleaseType{
		catalog.ReleaseAlbum,
		catalog.ReleaseAlbum,
		catalog.ReleaseAlbum,
		catalog.ReleaseEP,
		catalog.ReleaseSingle,
		catalog.ReleaseAlbum,
	}
	if diff := cmp.Diff(wantTypes, gotTypes); diff != "" {
		t.Fatalf("types mismatch (-want +got):\n%s", diff)
	}
	if cat.Releases[4].ID != "1005" || len(cat.Releases[4].Images) != 0 || cat.Releases[4].Formats != (catalog.Formats{}) {
		t.Fatalf("unexpected single 1005: %+v", cat.Releases[4])
	}
}

type countObserver struct {
	waits int
}

func (o *countObserver) Waiting(w httpclient.Wait) {
	if w.Status == http.StatusTooManyRequests {
		o.waits++
	}
}

func (o *countObserver) Resumed() {}

func TestWaitsOutRateLimiting(t *testing.T) {
	t.Parallel()

	token := loadFixture(t, "token.json")
	artist := loadFixture(t, "artist.json")
	page2 := loadFixture(t, "albums-page-2.json")

	var page2Calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/v1/oauth2/token":
			writeBody(t, w, token)
		case "/v2/artists/4242?countryCode=US&include=albums.coverArt,albums.usageRules":
			writeBody(t, w, artist)
		case page2PathQry:
			if page2Calls.Add(1) == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			writeBody(t, w, page2)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.RequestURI())
			w.WriteHeader(http.StatusNotImplemented)
		}
	})

	obs := &countObserver{}
	cat, err := FetchCatalog(t.Context(), newTestClient(handler, obs), mockEndpoints(), testCredentials(), providers.Query{
		ArtistID: "4242",
		Country:  "US",
		Include:  catalog.IncludeAlbums,
	})
	if err != nil {
		t.Fatalf("FetchCatalog: %v", err)
	}
	if len(cat.Releases) != 4 || obs.waits != 1 {
		t.Fatalf("releases=%d waits=%d, want 4 and 1", len(cat.Releases), obs.waits)
	}
}

func TestReportsUnknownArtist(t *testing.T) {
	t.Parallel()

	token := loadFixture(t, "token.json")
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/oauth2/token" {
			writeBody(t, w, token)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		writeBody(t, w, `{"errors":[{"code":"NOT_FOUND","detail":"Artist not found"}]}`)
	})

	_, err := FetchCatalog(t.Context(), newTestClient(handler, nil), mockEndpoints(), testCredentials(), providers.Query{
		ArtistID: "4242",
		Country:  "US",
		Include:  catalog.IncludeAlbums,
	})
	want := "TIDAL has no artist with ID 4242 (catalog country: US)"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

func TestReadsAlbumAndStillCovers(t *testing.T) {
	t.Parallel()

	token := loadFixture(t, "token.json")
	album := loadFixture(t, "album.json")

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/v1/oauth2/token":
			writeBody(t, w, token)
		case "/v2/albums/1003?countryCode=DE&include=coverArt":
			if r.Header.Get("Authorization") != testBearer || r.Header.Get("Accept") != testAccept {
				t.Errorf("bad headers: %+v", r.Header)
			}
			writeBody(t, w, album)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.RequestURI())
			w.WriteHeader(http.StatusNotImplemented)
		}
	})

	got, err := FetchAlbum(t.Context(), newTestClient(handler, nil), mockEndpoints(), testCredentials(), "1003", "DE")
	if err != nil {
		t.Fatalf("FetchAlbum: %v", err)
	}
	img := func(size uint32, suffix string) catalog.Image {
		return catalog.Image{
			URL:    "https://resources.tidal.com/images/roundhouse/" + suffix + ".jpg",
			Width:  new(size),
			Height: new(size),
		}
	}
	want := catalog.Release{
		ID:          "1003",
		Title:       "Live at the Roundhouse",
		ReleaseDate: "2019-11-22",
		ReleaseType: catalog.ReleaseAlbum,
		URL:         "https://tidal.com/album/1003/u",
		Images:      []catalog.Image{img(1280, "1280x1280"), img(640, "640x640"), img(80, "80x80")},
		Formats:     catalog.Formats{Lossless: true, Atmos: true},
		ByArtist:    true,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("FetchAlbum mismatch (-want +got):\n%s", diff)
	}
}

func TestReportsUnknownAlbum(t *testing.T) {
	t.Parallel()

	token := loadFixture(t, "token.json")
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/oauth2/token" {
			writeBody(t, w, token)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		writeBody(t, w, `{"errors":[{"status":"404","code":"NOT_FOUND","detail":"Resource not found"}]}`)
	})

	_, err := FetchAlbum(t.Context(), newTestClient(handler, nil), mockEndpoints(), testCredentials(), "1003", "US")
	want := "TIDAL has no album with ID 1003 (catalog country: US)"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

func TestHelpers(t *testing.T) {
	t.Parallel()

	ep := Endpoints()
	if got := nextPageURL(ep, links{Next: "/artists/1/relationships/albums?countryCode=US&page%5Bcursor%5D=x"}); got != "https://openapi.tidal.com/v2/artists/1/relationships/albums?countryCode=US&page%5Bcursor%5D=x&include=albums.coverArt,albums.usageRules" {
		t.Errorf("nextPageURL relative = %q", got)
	}
	if got := nextPageURL(ep, links{Next: "/artists/1/relationships/albums?include=albums.coverArt%2Calbums.usageRules&page%5Bcursor%5D=x"}); got != "https://openapi.tidal.com/v2/artists/1/relationships/albums?include=albums.coverArt%2Calbums.usageRules&page%5Bcursor%5D=x" {
		t.Errorf("nextPageURL with include = %q", got)
	}
	if got := nextPageURL(ep, links{}); got != "" {
		t.Errorf("empty nextPageURL = %q", got)
	}

	if got := displayTitle("Songs", ""); got != "Songs" {
		t.Errorf("displayTitle empty = %q", got)
	}
	if got := displayTitle("Songs", " "); got != "Songs" {
		t.Errorf("displayTitle space = %q", got)
	}
	if got := displayTitle("Songs", "Live"); got != "Songs (Live)" {
		t.Errorf("displayTitle version = %q", got)
	}
	if got := displayTitle("Songs (Live)", "live"); got != "Songs (Live)" {
		t.Errorf("displayTitle duplicate = %q", got)
	}

	if got := parseFormats([]string{"HIRES_LOSSLESS", "LOSSLESS"}); got != (catalog.Formats{Lossless: true, HiRes: true}) {
		t.Errorf("parseFormats hires = %+v", got)
	}
	if got := parseFormats([]string{"dolby_atmos", "SOMETHING_NEW"}); got != (catalog.Formats{Atmos: true}) {
		t.Errorf("parseFormats atmos = %+v", got)
	}

	if parseReleaseType("ALBUM") != catalog.ReleaseAlbum ||
		parseReleaseType("EP") != catalog.ReleaseEP ||
		parseReleaseType("SINGLE") != catalog.ReleaseSingle ||
		parseReleaseType("SOMETHING_NEW") != catalog.ReleaseAlbum ||
		parseReleaseType("") != catalog.ReleaseAlbum {
		t.Error("parseReleaseType returned unexpected value")
	}
}
