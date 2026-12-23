package link

import (
	"errors"
	"testing"

	"github.com/zunh-dev/album-covers/internal/catalog"
)

func TestParsesSpotifyArtistLinks(t *testing.T) {
	t.Parallel()

	const id = "7kWnE981vITXDnAD2cZmCV"
	want := Link{Kind: KindArtist, Service: catalog.ServiceSpotify, ID: id}
	for _, input := range []string{
		"https://open.spotify.com/artist/7kWnE981vITXDnAD2cZmCV",
		"https://open.spotify.com/artist/7kWnE981vITXDnAD2cZmCV?si=abc123",
		"https://open.spotify.com/intl-de/artist/7kWnE981vITXDnAD2cZmCV",
		"open.spotify.com/artist/7kWnE981vITXDnAD2cZmCV/",
		"spotify:artist:7kWnE981vITXDnAD2cZmCV",
	} {
		got, err := Parse(input)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = (%+v, %v), want (%+v, nil)", input, got, err, want)
		}
	}

	got, err := Parse("  http://OPEN.SPOTIFY.COM/artist/abc#top \n")
	wantTrim := Link{Kind: KindArtist, Service: catalog.ServiceSpotify, ID: "abc"}
	if err != nil || got != wantTrim {
		t.Fatalf("Parse trimmed = (%+v, %v), want (%+v, nil)", got, err, wantTrim)
	}
}

func TestParsesTidalArtistLinks(t *testing.T) {
	t.Parallel()

	want := Link{Kind: KindArtist, Service: catalog.ServiceTidal, ID: "3346"}
	for _, input := range []string{
		"https://tidal.com/artist/3346",
		"https://tidal.com/artist/3346/u",
		"https://tidal.com/browse/artist/3346",
		"https://listen.tidal.com/artist/3346",
		"https://www.tidal.com/browse/artist/3346?u",
		"tidal.com/artist/3346/albums",
	} {
		got, err := Parse(input)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = (%+v, %v), want (%+v, nil)", input, got, err, want)
		}
	}
}

func TestParsesTidalAlbumLinks(t *testing.T) {
	t.Parallel()

	want := Link{Kind: KindTidalAlbum, Service: catalog.ServiceTidal, ID: "300489840"}
	for _, input := range []string{
		"https://tidal.com/album/300489840/u",
		"https://tidal.com/album/300489840",
		"https://tidal.com/browse/album/300489840",
		"https://listen.tidal.com/album/300489840",
		"https://www.tidal.com/browse/album/300489840?play=true",
		"tidal.com/album/300489840/track/300489841",
	} {
		got, err := Parse(input)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = (%+v, %v), want (%+v, nil)", input, got, err, want)
		}
	}
}

func TestRejectsInvalidLinks(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		inputs []string
		want   error
	}{
		{
			name: "other sites",
			inputs: []string{
				"not a url",
				"",
				"https://example.com/artist/7kWnE981vITXDnAD2cZmCV",
				"https://open.spotify.com.evil.example/artist/abc",
				"https://nottidal.com/artist/1",
			},
			want: ErrUnsupported,
		},
		{
			name: "other pages",
			inputs: []string{
				"https://tidal.com/browse/track/12345",
				"https://tidal.com/playlist/0a1b2c3d",
				"https://open.spotify.com/playlist/7kWnE981vITXDnAD2cZmCV",
				"https://open.spotify.com/",
				"https://tidal.com/",
				"spotify:track:abc",
				"spotify:artist",
			},
			want: ErrUnsupportedPage,
		},
		{
			name: "spotify albums",
			inputs: []string{
				"https://open.spotify.com/album/7kWnE981vITXDnAD2cZmCV",
				"https://open.spotify.com/intl-de/album/7kWnE981vITXDnAD2cZmCV",
				"spotify:album:abc",
			},
			want: ErrSpotifyAlbum,
		},
		{
			name: "malformed ids",
			inputs: []string{
				"https://open.spotify.com/artist/not-valid_underscore",
				"https://open.spotify.com/artist",
				"https://tidal.com/artist/abc",
				"https://tidal.com/album/abc",
				"https://tidal.com/album",
				"spotify:artist:",
			},
			want: ErrInvalidID,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, input := range tc.inputs {
				_, err := Parse(input)
				if !errors.Is(err, tc.want) {
					t.Errorf("Parse(%q) error = %v, want %v", input, err, tc.want)
				}
			}
		})
	}
}
