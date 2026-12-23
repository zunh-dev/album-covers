package albums

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/zunh-dev/album-covers/internal/catalog"
)

func testImage(url string, size *uint32) catalog.Image {
	return catalog.Image{URL: url, Width: size, Height: size}
}

func testRelease(title, date string, rt catalog.ReleaseType) catalog.Release {
	return catalog.Release{
		ID:          title,
		Title:       title,
		ReleaseDate: date,
		ReleaseType: rt,
		URL:         "https://example.com/" + title,
		Images: []catalog.Image{
			testImage("small", new(uint32(64))),
			testImage(title+".jpg", new(uint32(640))),
		},
		ByArtist: true,
	}
}

func TestBestCoverPrefersLargestAndKeepsFirstOnTies(t *testing.T) {
	t.Parallel()

	images := []catalog.Image{
		testImage("small", new(uint32(64))),
		testImage("large", new(uint32(1280))),
		testImage("medium", new(uint32(640))),
		testImage("unknown", nil),
	}
	got, ok := BestCover(images)
	if !ok || got.URL != "large" {
		t.Fatalf("BestCover = (%+v, %v), want large", got, ok)
	}

	got, ok = BestCover([]catalog.Image{testImage("a", nil), testImage("b", nil)})
	if !ok || got.URL != "a" {
		t.Fatalf("unknown sizes BestCover = (%+v, %v), want a", got, ok)
	}

	got, ok = BestCover([]catalog.Image{testImage("a", new(uint32(640))), testImage("b", new(uint32(640)))})
	if !ok || got.URL != "a" {
		t.Fatalf("tied sizes BestCover = (%+v, %v), want a", got, ok)
	}

	if _, ok = BestCover(nil); ok {
		t.Fatal("empty images should return false")
	}
}

func TestFromRelease(t *testing.T) {
	t.Parallel()

	live := testRelease("Live in Tokyo", "2019-11-22", catalog.ReleaseAlbum)
	live.Formats = catalog.Formats{Lossless: true, Atmos: true}

	got, ok := FromRelease(live)
	if !ok {
		t.Fatal("expected Album")
	}
	want := Album{
		Title:       "Live in Tokyo",
		ReleaseDate: "2019-11-22",
		Category:    CategoryLiveAlbum,
		Badges:      []Badge{BadgeLossless, BadgeAtmos},
		URL:         "https://example.com/Live in Tokyo",
		Cover:       testImage("Live in Tokyo.jpg", new(uint32(640))),
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("FromRelease mismatch (-want +got):\n%s", diff)
	}

	coverless := testRelease("Blank", "2020", catalog.ReleaseAlbum)
	coverless.Images = nil
	if _, ok := FromRelease(coverless); ok {
		t.Fatal("expected false for release without covers")
	}
}

func TestNormalizeTitle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want string
	}{
		{"First Album (Deluxe)", "first album"},
		{"First Album [Remastered 2011]", "first album"},
		{"First Album  (Deluxe) – Remastered", "first album - remastered"},
		{"A \u2013 B", "a - b"},
		{"A\u2014B (x)", "a-b"},
		{"  A \t\n B  ", "a b"},
		{"Songs (Unclosed", "songs (unclosed"},
		{"Björk", "björk"},
	}

	for _, tc := range tests {
		if got := NormalizeTitle(tc.in); got != tc.want {
			t.Errorf("NormalizeTitle(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSegments(t *testing.T) {
	t.Parallel()

	got := slices.Collect(segments("A (b) [c] (d"))
	want := []segment{
		{text: "A "},
		{text: "b", qualifier: true},
		{text: " "},
		{text: "c", qualifier: true},
		{text: " (d"},
	}
	if diff := cmp.Diff(want, got, cmp.AllowUnexported(segment{})); diff != "" {
		t.Fatalf("segments mismatch (-want +got):\n%s", diff)
	}
}

func TestIsLikelyLive(t *testing.T) {
	t.Parallel()

	live := []string{
		"Live at Wembley",
		"Alive (Live)",
		"Greatest Hits [Live]",
		"Hits (Live from the Royal Albert Hall)",
		"MTV Unplugged",
		"Unplugged in New York",
		"Classics (MTV Unplugged)",
		"In Concert",
		"Hits (In Concert)",
		"On Stage",
		"The BBC Sessions",
		"Peel Session",
		"LIVE IN TOKYO",
	}
	for _, title := range live {
		if !IsLikelyLive(title) {
			t.Errorf("expected live: %q", title)
		}
	}

	studio := []string{
		"Abbey Road",
		"Alive",
		"Piano Concerto No. 1",
		"Hits (Deluxe Edition with Live Bonus Tracks)",
		"Delivery",
		"Stage Fright",
		"Back on the Stage Door",
		"Songs (Remastered 2011)",
	}
	for _, title := range studio {
		if IsLikelyLive(title) {
			t.Errorf("expected studio: %q", title)
		}
	}
}

func TestCategorizeLiveAppliesToAlbumsOnly(t *testing.T) {
	t.Parallel()

	tests := []struct {
		release catalog.Release
		want    Category
	}{
		{testRelease("Live in Paris", "2000", catalog.ReleaseAlbum), CategoryLiveAlbum},
		{testRelease("Paris", "2000", catalog.ReleaseAlbum), CategoryStudioAlbum},
		{testRelease("Live in Paris", "2000", catalog.ReleaseEP), CategoryEP},
		{testRelease("Live in Paris", "2000", catalog.ReleaseSingle), CategorySingle},
		{testRelease("Live", "2000", catalog.ReleaseCompilation), CategoryCompilation},
	}

	for _, tc := range tests {
		if got := Categorize(tc.release); got != tc.want {
			t.Errorf("Categorize(%q, %v) = %q, want %q", tc.release.Title, tc.release.ReleaseType, got, tc.want)
		}
	}
}

func TestSelectFiltersDeduplicatesAndSorts(t *testing.T) {
	t.Parallel()

	appearsOn := testRelease("Various Hits", "2016", catalog.ReleaseCompilation)
	appearsOn.ByArtist = false
	noCover := testRelease("Bare", "2017", catalog.ReleaseAlbum)
	noCover.Images = nil

	releases := []catalog.Release{
		testRelease("Night Drive (Deluxe Edition)", "2021-03-05", catalog.ReleaseAlbum),
		testRelease("Night Drive", "2021-03-05", catalog.ReleaseAlbum),
		testRelease("Night Drive", "2023-01-01", catalog.ReleaseAlbum),
		testRelease("Live at the Roundhouse", "2019-11", catalog.ReleaseAlbum),
		testRelease("first light", "2015", catalog.ReleaseAlbum),
		testRelease("Echoes", "2015", catalog.ReleaseAlbum),
		testRelease("Signals", "2018", catalog.ReleaseEP),
		appearsOn,
		noCover,
	}

	got := Select(releases, catalog.IncludeAlbums)
	type row struct {
		year     string
		title    string
		category Category
	}
	summary := make([]row, len(got))
	for i, a := range got {
		summary[i] = row{a.Year(), a.Title, a.Category}
	}
	want := []row{
		{"2015", "Echoes", CategoryStudioAlbum},
		{"2015", "first light", CategoryStudioAlbum},
		{"2019", "Live at the Roundhouse", CategoryLiveAlbum},
		{"2021", "Night Drive (Deluxe Edition)", CategoryStudioAlbum},
		{"2023", "Night Drive", CategoryStudioAlbum},
	}
	if diff := cmp.Diff(want, summary, cmp.AllowUnexported(row{})); diff != "" {
		t.Fatalf("Select mismatch (-want +got):\n%s", diff)
	}
	if got[0].Cover.URL != "Echoes.jpg" {
		t.Fatalf("cover URL = %q, want Echoes.jpg", got[0].Cover.URL)
	}
}

func TestSelectKeepsBestAudioCopy(t *testing.T) {
	t.Parallel()

	lossless := catalog.Formats{Lossless: true}
	hires := catalog.Formats{Lossless: true, HiRes: true}
	atmos := catalog.Formats{Atmos: true}

	copyRelease := func(id string, formats catalog.Formats) catalog.Release {
		r := testRelease("Signs", "2019-02-15", catalog.ReleaseAlbum)
		r.URL = "https://tidal.com/album/" + id + "/u"
		r.Formats = formats
		return r
	}

	got := Select([]catalog.Release{
		copyRelease("1", lossless),
		copyRelease("2", atmos),
		copyRelease("3", hires),
		copyRelease("4", hires),
	}, catalog.IncludeAlbums)
	if len(got) != 1 || got[0].URL != "https://tidal.com/album/3/u" {
		t.Fatalf("got %+v, want album 3", got)
	}
	if diff := cmp.Diff([]Badge{BadgeHiRes}, got[0].Badges); diff != "" {
		t.Fatalf("badges mismatch (-want +got):\n%s", diff)
	}

	got = Select([]catalog.Release{copyRelease("1", atmos), copyRelease("2", lossless)}, catalog.IncludeAlbums)
	if len(got) != 1 || got[0].URL != "https://tidal.com/album/2/u" {
		t.Fatalf("stereo should beat atmos-only: got %+v", got)
	}
}

func TestBadgesForFormats(t *testing.T) {
	t.Parallel()

	tests := []struct {
		formats catalog.Formats
		want    []Badge
	}{
		{catalog.Formats{}, []Badge{}},
		{catalog.Formats{Lossless: true}, []Badge{BadgeLossless}},
		{catalog.Formats{Lossless: true, HiRes: true}, []Badge{BadgeHiRes}},
		{catalog.Formats{Atmos: true}, []Badge{BadgeAtmos}},
		{catalog.Formats{Lossless: true, HiRes: true, Atmos: true}, []Badge{BadgeHiRes, BadgeAtmos}},
	}

	for _, tc := range tests {
		if diff := cmp.Diff(tc.want, BadgesForFormats(tc.formats)); diff != "" {
			t.Errorf("BadgesForFormats(%+v) mismatch (-want +got):\n%s", tc.formats, diff)
		}
	}
}

func TestSelectKeepsRequestedExtras(t *testing.T) {
	t.Parallel()

	releases := []catalog.Release{
		testRelease("Signals", "2018", catalog.ReleaseEP),
		testRelease("Hello", "2014", catalog.ReleaseSingle),
	}
	got := Select(releases, catalog.Include{EPs: true})
	if len(got) != 1 || got[0].Title != "Signals" {
		t.Fatalf("got %+v, want [Signals]", got)
	}
}

func TestCategoryCount(t *testing.T) {
	t.Parallel()

	if got := CategoryStudioAlbum.Count(1); got != "1 studio album" {
		t.Fatalf("got %q", got)
	}
	if got := CategoryEP.Count(2); got != "2 EPs" {
		t.Fatalf("got %q", got)
	}
}
