package spotify

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zunh-dev/album-covers/internal/catalog"
	"github.com/zunh-dev/album-covers/internal/credentials"
	"github.com/zunh-dev/album-covers/internal/httpclient"
	"github.com/zunh-dev/album-covers/internal/providers"
)

const (
	testArtistID = "0TestPilots00000000000"
	mockBase     = "https://mock.test"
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
	path := filepath.Join("..", "..", "..", "testdata", "fixtures", "spotify", name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	return strings.ReplaceAll(string(data), "https://api.spotify.com/v1", mockBase+"/v1")
}

func mockEndpoints() providers.Endpoints {
	return providers.Endpoints{
		TokenURL: mockBase + "/api/token",
		APIBase:  mockBase + "/v1",
	}
}

func testCredentials() credentials.Credentials {
	return credentials.Credentials{ClientID: "id", ClientSecret: "secret"}
}

func writeBody(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	if _, err := w.Write([]byte(body)); err != nil {
		t.Errorf("write mock response: %v", err)
	}
}

func happyPathHandler(t *testing.T, firstPageQuery string) (handler http.Handler, hits *int) {
	t.Helper()
	token := loadFixture(t, "token.json")
	artist := loadFixture(t, "artist.json")
	page1 := loadFixture(t, "albums-page-1.json")
	page2 := loadFixture(t, "albums-page-2.json")
	const bearer = "Bearer test-spotify-token"

	count := 0
	hits = &count
	handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/token":
			writeBody(t, w, token)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/artists/"+testArtistID:
			if r.Header.Get("Authorization") != bearer {
				t.Errorf("artist Authorization = %q", r.Header.Get("Authorization"))
			}
			writeBody(t, w, artist)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/artists/"+testArtistID+"/albums" && r.URL.RawQuery == firstPageQuery:
			if r.Header.Get("Authorization") != bearer {
				t.Errorf("page1 Authorization = %q", r.Header.Get("Authorization"))
			}
			writeBody(t, w, page1)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/artists/"+testArtistID+"/albums" && r.URL.RawQuery == "offset=10&limit=10&include_groups=album&market=US":
			if r.Header.Get("Authorization") != bearer {
				t.Errorf("page2 Authorization = %q", r.Header.Get("Authorization"))
			}
			writeBody(t, w, page2)
		default:
			t.Errorf("unexpected request %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
			w.WriteHeader(http.StatusNotImplemented)
		}
	})
	return handler, hits
}

func TestFollowsPaginationAndMapsEveryRelease(t *testing.T) {
	t.Parallel()

	handler, hits := happyPathHandler(t, "include_groups=album&market=US&limit=10")
	client := httpclient.New(catalog.ServiceSpotify, httpclient.DefaultRetryPolicy(), nil, httpclient.WithTransport(handlerTransport{handler: handler}))

	cat, err := FetchCatalog(t.Context(), client, mockEndpoints(), testCredentials(), providers.Query{
		ArtistID: testArtistID,
		Country:  "US",
		Include:  catalog.IncludeAlbums,
	})
	if err != nil {
		t.Fatalf("FetchCatalog: %v", err)
	}
	if *hits != 4 {
		t.Fatalf("hits = %d, want 4", *hits)
	}
	if cat.Service != catalog.ServiceSpotify || cat.Artist.Name != "The Test Pilots" {
		t.Fatalf("unexpected catalog header: %+v", cat.Artist)
	}
	if cat.Artist.URL != "https://open.spotify.com/artist/0TestPilots00000000000" {
		t.Fatalf("artist URL = %q", cat.Artist.URL)
	}
	if len(cat.Releases) != 7 {
		t.Fatalf("releases = %d, want 7", len(cat.Releases))
	}

	deluxe := cat.Releases[0]
	if deluxe.Title != "Night Drive (Deluxe Edition)" || deluxe.ReleaseDate != "2021-03-05" ||
		deluxe.ReleaseType != catalog.ReleaseAlbum || !deluxe.ByArtist ||
		deluxe.URL != "https://open.spotify.com/album/1NightDriveDeluxe00000" ||
		len(deluxe.Images) != 3 || deluxe.Images[0].Width == nil || *deluxe.Images[0].Width != 640 {
		t.Fatalf("unexpected deluxe release: %+v", deluxe)
	}

	// Missing external_urls falls back to ID-based URL.
	if cat.Releases[3].URL != "https://open.spotify.com/album/1FirstLight00000000000" {
		t.Fatalf("fallback URL = %q", cat.Releases[3].URL)
	}
	// Single with 5 tracks -> EP; single with 1 track -> Single.
	if cat.Releases[4].ReleaseType != catalog.ReleaseEP {
		t.Fatalf("5-track single ReleaseType = %v, want EP", cat.Releases[4].ReleaseType)
	}
	if cat.Releases[5].ReleaseType != catalog.ReleaseSingle || cat.Releases[5].Images[0].Width != nil {
		t.Fatalf("1-track single = %+v", cat.Releases[5])
	}
	// Compilation by Various Artists only -> ByArtist == false.
	if cat.Releases[6].ReleaseType != catalog.ReleaseCompilation || cat.Releases[6].ByArtist {
		t.Fatalf("sampler = %+v", cat.Releases[6])
	}
}

func TestAsksForRequestedGroupsAndCountry(t *testing.T) {
	t.Parallel()

	handler, hits := happyPathHandler(t, "include_groups=album,single,compilation&market=DE&limit=10")
	client := httpclient.New(catalog.ServiceSpotify, httpclient.DefaultRetryPolicy(), nil, httpclient.WithTransport(handlerTransport{handler: handler}))

	if _, err := FetchCatalog(t.Context(), client, mockEndpoints(), testCredentials(), providers.Query{
		ArtistID: testArtistID,
		Country:  "DE",
		Include:  catalog.IncludeAll,
	}); err != nil {
		t.Fatalf("FetchCatalog: %v", err)
	}
	if *hits != 4 {
		t.Fatalf("hits = %d, want 4", *hits)
	}
}

func TestIncludeGroupsCombinations(t *testing.T) {
	t.Parallel()

	tests := []struct {
		inc  catalog.Include
		want string
	}{
		{catalog.IncludeAlbums, "album"},
		{catalog.Include{EPs: true}, "album,single"},
		{catalog.Include{Singles: true}, "album,single"},
		{catalog.Include{Compilations: true}, "album,compilation"},
		{catalog.IncludeAll, "album,single,compilation"},
	}
	for _, tc := range tests {
		if got := includeGroups(tc.inc); got != tc.want {
			t.Errorf("includeGroups(%+v) = %q, want %q", tc.inc, got, tc.want)
		}
	}
}

func TestReportsUnknownArtist(t *testing.T) {
	t.Parallel()

	token := loadFixture(t, "token.json")
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/token" {
			writeBody(t, w, token)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		writeBody(t, w, `{"error":{"status":404,"message":"Resource not found"}}`)
	})
	client := httpclient.New(catalog.ServiceSpotify, httpclient.DefaultRetryPolicy(), nil, httpclient.WithTransport(handlerTransport{handler: handler}))

	_, err := FetchCatalog(t.Context(), client, mockEndpoints(), testCredentials(), providers.Query{
		ArtistID: testArtistID,
		Country:  "US",
		Include:  catalog.IncludeAlbums,
	})
	want := "Spotify has no artist with ID 0TestPilots00000000000 (catalog country: US)"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

func TestQuotesSpotifyExplanationForOtherErrors(t *testing.T) {
	t.Parallel()

	token := loadFixture(t, "token.json")
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/token" {
			writeBody(t, w, token)
			return
		}
		w.WriteHeader(http.StatusForbidden)
		writeBody(t, w, `{"error":{"status":403,"message":"Active premium subscription required for the owner of the app."}}`)
	})
	client := httpclient.New(catalog.ServiceSpotify, httpclient.DefaultRetryPolicy(), nil, httpclient.WithTransport(handlerTransport{handler: handler}))

	_, err := FetchCatalog(t.Context(), client, mockEndpoints(), testCredentials(), providers.Query{
		ArtistID: testArtistID,
		Country:  "US",
		Include:  catalog.IncludeAlbums,
	})
	want := "Spotify answered HTTP 403 while fetching the artist: Active premium subscription required for the owner of the app."
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}
