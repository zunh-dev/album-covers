package output

import (
	"bytes"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/zunh-dev/album-covers/internal/albums"
	"github.com/zunh-dev/album-covers/internal/catalog"
	"github.com/zunh-dev/album-covers/internal/style"
)

func sampleReport() Report {
	album := func(title, date string, cat albums.Category, id string, size *uint32, badges ...albums.Badge) albums.Album {
		return albums.Album{
			Title:       title,
			ReleaseDate: date,
			Category:    cat,
			Badges:      badges,
			URL:         "https://tidal.com/album/" + id + "/u",
			Cover: catalog.Image{
				URL:    "https://img.example/" + id + ".jpg",
				Width:  size,
				Height: size,
			},
		}
	}
	return Report{
		Service: catalog.ServiceTidal,
		Country: "US",
		Artist: catalog.Artist{
			ID:   "1",
			Name: "The Test Pilots",
			URL:  "https://tidal.com/artist/1/u",
		},
		Include: catalog.IncludeAlbums,
		Albums: []albums.Album{
			album("First Light", "2015", albums.CategoryStudioAlbum, "10", new(uint32(1280)), albums.BadgeHiRes),
			album("Live at the Roundhouse", "2019-11", albums.CategoryLiveAlbum, "20", nil),
			album("Night Drive", "2021-03-05", albums.CategoryStudioAlbum, "30", new(uint32(640)), albums.BadgeLossless, albums.BadgeAtmos),
		},
	}
}

func sampleAlbumReport() AlbumReport {
	r := sampleReport()
	return AlbumReport{
		Service: catalog.ServiceTidal,
		Country: "US",
		Album:   r.Albums[0],
	}
}

func TestTextGroupsAlbumsByCategory(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	if err := WriteText(&buf, sampleReport(), style.Plain()); err != nil {
		t.Fatal(err)
	}
	want := "Studio albums (2)\n\n" +
		"  2015  First Light  [Hi-Res]\n" +
		"        album  https://tidal.com/album/10/u\n" +
		"        cover  https://img.example/10.jpg\n" +
		"  2021  Night Drive  [Lossless] [Atmos]\n" +
		"        album  https://tidal.com/album/30/u\n" +
		"        cover  https://img.example/30.jpg\n\n" +
		"Live albums (1)\n\n" +
		"  2019  Live at the Roundhouse\n" +
		"        album  https://tidal.com/album/20/u\n" +
		"        cover  https://img.example/20.jpg\n"
	if diff := cmp.Diff(want, buf.String()); diff != "" {
		t.Fatalf("WriteText mismatch (-want +got):\n%s", diff)
	}
}

func TestTextIsStyled(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	if err := WriteText(&buf, sampleReport(), style.ANSI()); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	if !strings.HasPrefix(got, "\x1b[1mStudio albums\x1b[0m\x1b[2m (2)\x1b[0m\n") {
		t.Fatalf("unexpected styled prefix: %q", got)
	}
	if !strings.Contains(got, "First Light  \x1b[35m[Hi-Res]\x1b[0m\n") {
		t.Fatalf("missing styled badge in %q", got)
	}
}

func TestSummaryCountsAndEmptyHint(t *testing.T) {
	t.Parallel()

	r := sampleReport()
	var buf bytes.Buffer
	if err := WriteSummary(&buf, r, style.Plain()); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "The Test Pilots on TIDAL (US): 2 studio albums, 1 live album\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	r.Albums = nil
	buf.Reset()
	if err := WriteSummary(&buf, r, style.Plain()); err != nil {
		t.Fatal(err)
	}
	wantEmpty := "The Test Pilots on TIDAL (US): no releases with cover art found.\n" +
		"Hint: use --include all to list EPs, singles and compilations too.\n"
	if buf.String() != wantEmpty {
		t.Fatalf("got %q, want %q", buf.String(), wantEmpty)
	}

	r.Include = catalog.IncludeAll
	buf.Reset()
	if err := WriteSummary(&buf, r, style.Plain()); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "The Test Pilots on TIDAL (US): no releases with cover art found.\n" {
		t.Fatalf("unexpected summary with IncludeAll: %q", buf.String())
	}
}

func TestCopiedMessages(t *testing.T) {
	t.Parallel()

	r := sampleReport()
	var buf bytes.Buffer
	if err := WriteCopied(&buf, r, style.Plain()); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "Copied 2 studio albums and 1 live album by The Test Pilots to the clipboard.\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	r.Albums[0].Category = albums.CategoryEP
	r.Albums[1].Category = albums.CategorySingle
	buf.Reset()
	if err := WriteCopied(&buf, r, style.Plain()); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "Copied 1 studio album, 1 EP and 1 single by The Test Pilots to the clipboard.\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	r.Albums = r.Albums[:1]
	buf.Reset()
	if err := WriteCopied(&buf, r, style.Plain()); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "Copied 1 EP by The Test Pilots to the clipboard.\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCopiedAlbumNamesAlbum(t *testing.T) {
	t.Parallel()

	ar := sampleAlbumReport()
	var buf bytes.Buffer
	if err := WriteCopiedAlbum(&buf, ar, FormatText, style.Plain()); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "Copied the cover link of “First Light” to the clipboard.\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	buf.Reset()
	if err := WriteCopiedAlbum(&buf, ar, FormatJSON, style.Plain()); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "Copied “First Light” to the clipboard.\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestJSONIsStableDocument(t *testing.T) {
	t.Parallel()

	r := sampleReport()
	r.Albums = r.Albums[:2]

	var buf bytes.Buffer
	if err := WriteJSON(&buf, r); err != nil {
		t.Fatal(err)
	}
	want := `{
  "provider": "tidal",
  "country": "US",
  "artist": {
    "id": "1",
    "name": "The Test Pilots",
    "url": "https://tidal.com/artist/1/u"
  },
  "albums": [
    {
      "title": "First Light",
      "release_date": "2015",
      "category": "studio_album",
      "badges": [
        "hires"
      ],
      "url": "https://tidal.com/album/10/u",
      "cover": {
        "url": "https://img.example/10.jpg",
        "width": 1280,
        "height": 1280
      }
    },
    {
      "title": "Live at the Roundhouse",
      "release_date": "2019-11",
      "category": "live_album",
      "badges": [],
      "url": "https://tidal.com/album/20/u",
      "cover": {
        "url": "https://img.example/20.jpg",
        "width": null,
        "height": null
      }
    }
  ]
}
`
	if diff := cmp.Diff(want, buf.String()); diff != "" {
		t.Fatalf("WriteJSON mismatch (-want +got):\n%s", diff)
	}
}

func TestAlbumCoverAndJSON(t *testing.T) {
	t.Parallel()

	ar := sampleAlbumReport()
	var buf bytes.Buffer
	if err := WriteCover(&buf, ar); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "https://img.example/10.jpg\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	buf.Reset()
	if err := WriteJSON(&buf, ar); err != nil {
		t.Fatal(err)
	}
	want := `{
  "provider": "tidal",
  "country": "US",
  "album": {
    "title": "First Light",
    "release_date": "2015",
    "category": "studio_album",
    "badges": [
      "hires"
    ],
    "url": "https://tidal.com/album/10/u",
    "cover": {
      "url": "https://img.example/10.jpg",
      "width": 1280,
      "height": 1280
    }
  }
}
`
	if diff := cmp.Diff(want, buf.String()); diff != "" {
		t.Fatalf("album WriteJSON mismatch (-want +got):\n%s", diff)
	}
}
