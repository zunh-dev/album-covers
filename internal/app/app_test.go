package app_test

import (
	"bytes"
	"context"
	json "encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/zunh-dev/album-covers/internal/app"
	"github.com/zunh-dev/album-covers/internal/catalog"
	"github.com/zunh-dev/album-covers/internal/cli"
	"github.com/zunh-dev/album-covers/internal/clipboard"
	"github.com/zunh-dev/album-covers/internal/credentials"
	"github.com/zunh-dev/album-covers/internal/httpclient"
	"github.com/zunh-dev/album-covers/internal/providers"
	"github.com/zunh-dev/album-covers/internal/style"
)

const (
	mockBase       = "https://mock.test"
	spotifyLink    = "https://open.spotify.com/artist/0TestPilots00000000000?si=share"
	tidalLink      = "https://tidal.com/artist/4242/u"
	tidalAlbumLink = "https://tidal.com/album/1003/u"
)

type handlerTransport struct {
	handler http.Handler
}

func (t handlerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	t.handler.ServeHTTP(rec, req)
	return rec.Result(), nil
}

type fakeClipboard struct {
	copied bool
	text   string
	broken bool
}

func (f *fakeClipboard) Copy(_ context.Context, text string) error {
	if f.broken {
		return &clipboard.ExecError{Tool: "xclip", Reason: "exit status 1"}
	}
	f.copied = true
	f.text = text
	return nil
}

type eventRecorder struct {
	events []string
}

func (e *eventRecorder) Start(s catalog.Service) {
	e.events = append(e.events, "start "+s.Name())
}

func (e *eventRecorder) Finish() {
	// Progress.Finish is called both explicitly and via defer; record the first finish.
	if len(e.events) > 0 && e.events[len(e.events)-1] == "finish" {
		return
	}
	e.events = append(e.events, "finish")
}

func (e *eventRecorder) Waiting(w httpclient.Wait) {
	e.events = append(e.events, fmt.Sprintf("waiting after HTTP %d", w.Status))
}

func (e *eventRecorder) Resumed() {}

type runOutput struct {
	stdout        string
	stderr        string
	events        []string
	copied        bool
	clipboardText string
}

func loadFixture(t *testing.T, rel string) string {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "fixtures", rel)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	return strings.ReplaceAll(string(data), "https://api.spotify.com/v1", mockBase+"/spotify/v1")
}

func testConfig(handler http.Handler) app.Config {
	retry := httpclient.DefaultRetryPolicy()
	retry.Backoff = 0
	return app.Config{
		Credentials: credentials.New().WithVars(map[string]string{
			"SPOTIFY_CLIENT_ID":     "id",
			"SPOTIFY_CLIENT_SECRET": "secret",
			"TIDAL_CLIENT_ID":       "id",
			"TIDAL_CLIENT_SECRET":   "secret",
		}),
		Spotify: providers.Endpoints{
			TokenURL: mockBase + "/spotify/api/token",
			APIBase:  mockBase + "/spotify/v1",
		},
		Tidal: providers.Endpoints{
			TokenURL: mockBase + "/tidal/token",
			APIBase:  mockBase + "/tidal/v2",
		},
		Retry:     retry,
		Transport: handlerTransport{handler: handler},
		Clipboard: &fakeClipboard{},
	}
}

func runCovers(t *testing.T, cfg app.Config, argv ...string) (runOutput, error) {
	t.Helper()
	parsed, err := cli.Parse(argv)
	if err != nil {
		t.Fatalf("cli.Parse(%v): %v", argv, err)
	}

	cb := &fakeClipboard{}
	if existing, ok := cfg.Clipboard.(*fakeClipboard); ok && existing.broken {
		cb = existing
	}
	cfg.Clipboard = cb

	var stdout, stderr bytes.Buffer
	events := &eventRecorder{}
	err = app.Run(t.Context(), parsed.Options, cfg, app.Streams{
		Out:        &stdout,
		Err:        &stderr,
		OutPalette: style.Plain(),
		ErrPalette: style.Plain(),
		Progress:   events,
	})
	return runOutput{
		stdout:        stdout.String(),
		stderr:        stderr.String(),
		events:        events.events,
		copied:        cb.copied,
		clipboardText: cb.text,
	}, err
}

func writeBody(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	if _, err := w.Write([]byte(body)); err != nil {
		t.Errorf("write mock response: %v", err)
	}
}

func mockSpotify(t *testing.T, includeGroups string) http.Handler {
	t.Helper()
	const artistPath = "/spotify/v1/artists/0TestPilots00000000000"
	token := loadFixture(t, "spotify/token.json")
	artist := loadFixture(t, "spotify/artist.json")
	page1 := loadFixture(t, "spotify/albums-page-1.json")
	page2 := loadFixture(t, "spotify/albums-page-2.json")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/spotify/api/token":
			writeBody(t, w, token)
		case r.Method == http.MethodGet && r.URL.Path == artistPath:
			writeBody(t, w, artist)
		case r.Method == http.MethodGet && r.URL.Path == artistPath+"/albums" &&
			r.URL.RawQuery == fmt.Sprintf("include_groups=%s&market=US&limit=10", includeGroups):
			writeBody(t, w, page1)
		case r.Method == http.MethodGet && r.URL.Path == artistPath+"/albums" &&
			r.URL.RawQuery == "offset=10&limit=10&include_groups=album&market=US":
			writeBody(t, w, page2)
		default:
			t.Errorf("unexpected spotify request %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
			w.WriteHeader(http.StatusNotImplemented)
		}
	})
}

func mockTidalAlbum(t *testing.T, country, body string) http.Handler {
	t.Helper()
	token := loadFixture(t, "tidal/token.json")
	wantURI := fmt.Sprintf("/tidal/v2/albums/1003?countryCode=%s&include=coverArt", country)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/tidal/token":
			writeBody(t, w, token)
		case r.Method == http.MethodGet && r.URL.RequestURI() == wantURI:
			writeBody(t, w, body)
		default:
			t.Errorf("unexpected tidal request %s %s", r.Method, r.URL.RequestURI())
			w.WriteHeader(http.StatusNotImplemented)
		}
	})
}

func TestTextOutputSplitsSummaryAndAlbums(t *testing.T) {
	t.Parallel()

	out, err := runCovers(t, testConfig(mockSpotify(t, "album")), spotifyLink)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if want := "The Test Pilots on Spotify (US): 2 studio albums, 1 live album\n\n"; out.stderr != want {
		t.Fatalf("stderr = %q, want %q", out.stderr, want)
	}
	wantStdout := "Studio albums (2)\n\n" +
		"  2015  First Light\n" +
		"        album  https://open.spotify.com/album/1FirstLight00000000000\n" +
		"        cover  https://i.scdn.co/image/ab67616d0000b273firstlight\n" +
		"  2021  Night Drive (Deluxe Edition)\n" +
		"        album  https://open.spotify.com/album/1NightDriveDeluxe00000\n" +
		"        cover  https://i.scdn.co/image/ab67616d0000b273nightdrivedeluxe\n\n" +
		"Live albums (1)\n\n" +
		"  2019  Live at the Roundhouse\n" +
		"        album  https://open.spotify.com/album/1LiveRoundhouse0000000\n" +
		"        cover  https://i.scdn.co/image/ab67616d0000b273roundhouse\n"
	if diff := cmp.Diff(wantStdout, out.stdout); diff != "" {
		t.Fatalf("stdout mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"start Spotify", "finish"}, out.events); diff != "" {
		t.Fatalf("events mismatch (-want +got):\n%s", diff)
	}
	if out.copied {
		t.Fatal("should not copy without --copy")
	}
}

func TestIncludeAllAddsExtrasWithoutOtherArtists(t *testing.T) {
	t.Parallel()

	out, err := runCovers(t, testConfig(mockSpotify(t, "album,single,compilation")), "--quiet", "--include", "all", spotifyLink)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.stderr != "" || len(out.events) != 0 {
		t.Fatalf("quiet should suppress stderr and events: stderr=%q events=%v", out.stderr, out.events)
	}
	if !strings.Contains(out.stdout, "EPs (1)\n\n  2018  Signals\n") {
		t.Errorf("missing EP in:\n%s", out.stdout)
	}
	if !strings.Contains(out.stdout, "Singles (1)\n\n  2014  Hello\n") {
		t.Errorf("missing single in:\n%s", out.stdout)
	}
	if strings.Contains(out.stdout, "Indie Sampler") {
		t.Errorf("should not include various-artists release:\n%s", out.stdout)
	}
}

func TestJSONOutputIsOneDocumentOnStdout(t *testing.T) {
	t.Parallel()

	out, err := runCovers(t, testConfig(mockSpotify(t, "album")), "--json", spotifyLink)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.stderr != "" {
		t.Fatalf("unexpected stderr: %q", out.stderr)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out.stdout), &doc); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out.stdout)
	}
	if doc["provider"] != "spotify" || doc["country"] != "US" {
		t.Fatalf("unexpected top-level fields: %+v", doc)
	}
	albumsSlice, ok := doc["albums"].([]any)
	if !ok || len(albumsSlice) != 3 {
		t.Fatalf("albums = %#v", doc["albums"])
	}
}

func TestTidalEndToEndWithRateLimitedPage(t *testing.T) {
	t.Parallel()

	token := loadFixture(t, "tidal/token.json")
	artist := loadFixture(t, "tidal/artist.json")
	page2 := loadFixture(t, "tidal/albums-page-2.json")
	const page2URI = "/tidal/v2/artists/4242/relationships/albums?countryCode=US&page%5Bcursor%5D=page2&include=albums.coverArt,albums.usageRules"

	var page2Calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/tidal/token":
			writeBody(t, w, token)
		case "/tidal/v2/artists/4242?countryCode=US&include=albums.coverArt,albums.usageRules":
			writeBody(t, w, artist)
		case page2URI:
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

	out, err := runCovers(t, testConfig(handler), tidalLink)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if diff := cmp.Diff([]string{"start TIDAL", "waiting after HTTP 429", "finish"}, out.events); diff != "" {
		t.Fatalf("events mismatch (-want +got):\n%s", diff)
	}
	if want := "The Test Pilots on TIDAL (US): 2 studio albums, 1 live album\n\n"; out.stderr != want {
		t.Fatalf("stderr = %q, want %q", out.stderr, want)
	}
	wantStdout := "Studio albums (2)\n\n" +
		"  2015  First Light  [Hi-Res]\n" +
		"        album  https://tidal.com/album/1006/u\n" +
		"        cover  https://resources.tidal.com/images/first/light/1280x1280.jpg\n" +
		"  2021  Night Drive (Deluxe Edition)  [Hi-Res]\n" +
		"        album  https://tidal.com/album/1002/u\n" +
		"        cover  https://resources.tidal.com/images/night/drive/1280x1280.jpg\n\n" +
		"Live albums (1)\n\n" +
		"  2019  Live at the Roundhouse  [Lossless] [Atmos]\n" +
		"        album  https://tidal.com/album/1003/u\n" +
		"        cover  https://resources.tidal.com/images/roundhouse/1280x1280.jpg\n"
	if diff := cmp.Diff(wantStdout, out.stdout); diff != "" {
		t.Fatalf("stdout mismatch (-want +got):\n%s", diff)
	}
}

func TestRejectedCredentialsQuoteServiceExplanation(t *testing.T) {
	t.Parallel()

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		writeBody(t, w, `{"error":"invalid_client","error_description":"Invalid client secret"}`)
	})

	_, err := runCovers(t, testConfig(handler), spotifyLink)
	want := "Spotify did not accept the client credentials: Invalid client secret\n" +
		"Check SPOTIFY_CLIENT_ID and SPOTIFY_CLIENT_SECRET."
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

func TestCoversCountryAndOverride(t *testing.T) {
	t.Parallel()

	album := loadFixture(t, "tidal/album.json")

	cfg := testConfig(mockTidalAlbum(t, "FI", album))
	cfg.Credentials = cfg.Credentials.Clone().WithVars(map[string]string{"COVERS_COUNTRY": "fi"})
	out, err := runCovers(t, cfg, "--json", tidalAlbumLink)
	if err != nil {
		t.Fatalf("run FI: %v", err)
	}
	var doc map[string]any
	if unmarshalErr := json.Unmarshal([]byte(out.stdout), &doc); unmarshalErr != nil {
		t.Fatal(unmarshalErr)
	}
	if doc["country"] != "FI" {
		t.Fatalf("country = %v, want FI", doc["country"])
	}

	// --country wins over COVERS_COUNTRY.
	cfg2 := testConfig(mockTidalAlbum(t, "SE", album))
	cfg2.Credentials = cfg2.Credentials.Clone().WithVars(map[string]string{"COVERS_COUNTRY": "FI"})
	if _, runErr := runCovers(t, cfg2, "--country", "se", tidalAlbumLink); runErr != nil {
		t.Fatalf("run SE override: %v", runErr)
	}

	// Bad COVERS_COUNTRY stops before any HTTP call.
	var requests atomic.Int32
	cfg3 := testConfig(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	cfg3.Credentials = cfg3.Credentials.Clone().WithVars(map[string]string{"COVERS_COUNTRY": "Finland"})
	_, err = runCovers(t, cfg3, tidalAlbumLink)
	if requests.Load() != 0 {
		t.Fatalf("expected 0 HTTP requests, got %d", requests.Load())
	}
	if err == nil || !strings.HasPrefix(err.Error(), "COVERS_COUNTRY must be a two-letter country code like FI or US, not \"Finland\"\n") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestAlbumLinkTextJSONAndMissingCover(t *testing.T) {
	t.Parallel()

	album := loadFixture(t, "tidal/album.json")
	out, err := runCovers(t, testConfig(mockTidalAlbum(t, "US", album)), tidalAlbumLink)
	if err != nil {
		t.Fatalf("run album text: %v", err)
	}
	if out.stdout != "https://resources.tidal.com/images/roundhouse/1280x1280.jpg\n" || out.stderr != "" {
		t.Fatalf("unexpected output: stdout=%q stderr=%q", out.stdout, out.stderr)
	}

	outJSON, err := runCovers(t, testConfig(mockTidalAlbum(t, "US", album)), "--json", tidalAlbumLink)
	if err != nil {
		t.Fatalf("run album json: %v", err)
	}
	var doc map[string]any
	if unmarshalErr := json.Unmarshal([]byte(outJSON.stdout), &doc); unmarshalErr != nil {
		t.Fatal(unmarshalErr)
	}
	if doc["provider"] != "tidal" || doc["album"] == nil {
		t.Fatalf("unexpected album json: %+v", doc)
	}

	videoOnly := `{
		"data": {
			"id": "1003",
			"type": "albums",
			"attributes": { "title": "Live at the Roundhouse", "albumType": "ALBUM" },
			"relationships": { "coverArt": { "data": [ { "id": "video", "type": "artworks" } ] } }
		},
		"included": [{
			"id": "video",
			"type": "artworks",
			"attributes": {
				"mediaType": "VIDEO",
				"files": [ { "href": "https://resources.tidal.com/videos/x/1280x1280.mp4" } ]
			}
		}]
	}`
	_, err = runCovers(t, testConfig(mockTidalAlbum(t, "US", videoOnly)), tidalAlbumLink)
	if err == nil || err.Error() != "TIDAL has no cover art for the album with ID 1003" {
		t.Fatalf("err = %v", err)
	}
}

func TestCopyModes(t *testing.T) {
	t.Parallel()

	// --json --copy
	out, err := runCovers(t, testConfig(mockSpotify(t, "album")), "--json", "--copy", spotifyLink)
	if err != nil {
		t.Fatalf("copy json: %v", err)
	}
	if out.stdout != "" || out.stderr != "Copied 2 studio albums and 1 live album by The Test Pilots to the clipboard.\n" {
		t.Fatalf("unexpected streams: stdout=%q stderr=%q", out.stdout, out.stderr)
	}
	printed, err := runCovers(t, testConfig(mockSpotify(t, "album")), "--json", spotifyLink)
	if err != nil {
		t.Fatal(err)
	}
	if !out.copied || out.clipboardText != printed.stdout {
		t.Fatalf("clipboard text mismatch")
	}

	// --copy in text mode strips ANSI even when stdout palette is ANSI
	parsed, err := cli.Parse([]string{"--copy", spotifyLink})
	if err != nil {
		t.Fatal(err)
	}
	cb := &fakeClipboard{}
	cfg := testConfig(mockSpotify(t, "album"))
	cfg.Clipboard = cb
	var stdout, stderr bytes.Buffer
	if runErr := app.Run(t.Context(), parsed.Options, cfg, app.Streams{
		Out:        &stdout,
		Err:        &stderr,
		OutPalette: style.ANSI(),
		ErrPalette: style.Plain(),
	}); runErr != nil {
		t.Fatal(runErr)
	}
	if stdout.Len() != 0 || strings.Contains(cb.text, "\x1b") || !strings.HasPrefix(cb.text, "Studio albums (2)\n\n  2015  First Light\n") {
		t.Fatalf("unexpected plain clipboard text: %q", cb.text)
	}

	// --json --copy --quiet
	outQuiet, err := runCovers(t, testConfig(mockSpotify(t, "album")), "--json", "--copy", "--quiet", spotifyLink)
	if err != nil || outQuiet.stdout != "" || outQuiet.stderr != "" || !strings.Contains(outQuiet.clipboardText, `"The Test Pilots"`) {
		t.Fatalf("quiet copy: err=%v out=%+v", err, outQuiet)
	}

	// Empty artist leaves clipboard untouched
	token := loadFixture(t, "tidal/token.json")
	emptyArtist := `{"data":{"id":"4242","type":"artists","attributes":{"name":"The Test Pilots"},"relationships":{"albums":{"data":[],"links":{}}}},"included":[]}`
	emptyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tidal/token" {
			writeBody(t, w, token)
			return
		}
		writeBody(t, w, emptyArtist)
	})
	outEmpty, err := runCovers(t, testConfig(emptyHandler), "--json", "--copy", tidalLink)
	if err != nil {
		t.Fatal(err)
	}
	if outEmpty.copied || outEmpty.stdout != "" || !strings.Contains(outEmpty.stderr, "no releases with cover art found.") {
		t.Fatalf("empty copy: %+v", outEmpty)
	}

	// Album --copy text & json
	album := loadFixture(t, "tidal/album.json")
	outAlbText, err := runCovers(t, testConfig(mockTidalAlbum(t, "US", album)), "--copy", tidalAlbumLink)
	if err != nil || outAlbText.stderr != "Copied the cover link of “Live at the Roundhouse” to the clipboard.\n" ||
		outAlbText.clipboardText != "https://resources.tidal.com/images/roundhouse/1280x1280.jpg\n" {
		t.Fatalf("album copy text: err=%v out=%+v", err, outAlbText)
	}
	outAlbJSON, err := runCovers(t, testConfig(mockTidalAlbum(t, "US", album)), "--copy", "--json", tidalAlbumLink)
	if err != nil || outAlbJSON.stderr != "Copied “Live at the Roundhouse” to the clipboard.\n" ||
		!strings.Contains(outAlbJSON.clipboardText, `"album": {`) {
		t.Fatalf("album copy json: err=%v out=%+v", err, outAlbJSON)
	}

	// Broken clipboard returns error without writing stdout/stderr
	brokenCfg := testConfig(mockSpotify(t, "album"))
	brokenCfg.Clipboard = &fakeClipboard{broken: true}
	outBroken, err := runCovers(t, brokenCfg, "--json", "--copy", spotifyLink)
	wantBroken := "couldn't copy to the clipboard: xclip failed (exit status 1)\nLeave out --copy to print the output instead."
	if err == nil || err.Error() != wantBroken || outBroken.stdout != "" || outBroken.stderr != "" {
		t.Fatalf("broken clipboard: err=%v out=%+v", err, outBroken)
	}
}
