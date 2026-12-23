package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/zunh-dev/album-covers/internal/catalog"
	"github.com/zunh-dev/album-covers/internal/link"
	"github.com/zunh-dev/album-covers/internal/output"
	"github.com/zunh-dev/album-covers/internal/style"
)

func TestBareLinkUsesDefaults(t *testing.T) {
	t.Parallel()

	p, err := Parse([]string{"https://tidal.com/artist/1"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if p.Options.Link != (link.Link{Kind: link.KindArtist, Service: catalog.ServiceTidal, ID: "1"}) {
		t.Fatalf("link = %+v", p.Options.Link)
	}
	if p.Options.Include != catalog.IncludeAlbums || p.Options.Country != "" ||
		p.Options.Format != output.FormatText || p.Options.Copy || p.Options.Quiet || p.Color != style.ColorAuto {
		t.Fatalf("unexpected defaults: %+v", p)
	}
}

func TestTakesTidalAlbumLink(t *testing.T) {
	t.Parallel()

	p, err := Parse([]string{"https://tidal.com/album/300489840/u"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := link.Link{Kind: link.KindTidalAlbum, Service: catalog.ServiceTidal, ID: "300489840"}
	if p.Options.Link != want {
		t.Fatalf("link = %+v, want %+v", p.Options.Link, want)
	}
}

func TestOptionsInBothSpellings(t *testing.T) {
	t.Parallel()

	p, err := Parse([]string{
		"--include", "eps",
		"--include=single",
		"--country=de",
		"--format", "json",
		"--quiet",
		"spotify:artist:abc",
	})
	if err != nil {
		t.Fatalf("Parse long: %v", err)
	}
	if p.Options.Include != (catalog.Include{EPs: true, Singles: true}) ||
		p.Options.Country != "DE" || p.Options.Format != output.FormatJSON || !p.Options.Quiet {
		t.Fatalf("unexpected long parse: %+v", p.Options)
	}

	p, err = Parse([]string{
		"spotify:artist:abc",
		"-i", "eps,compilations",
		"-c", "gb",
		"-f", "json",
		"-q",
	})
	if err != nil {
		t.Fatalf("Parse short after positional: %v", err)
	}
	if p.Options.Include != (catalog.Include{EPs: true, Compilations: true}) ||
		p.Options.Country != "GB" || p.Options.Format != output.FormatJSON || !p.Options.Quiet {
		t.Fatalf("unexpected short parse: %+v", p.Options)
	}
}

func TestIncludeAllJSONAndCopy(t *testing.T) {
	t.Parallel()

	p, err := Parse([]string{"--json", "-i", "all", "--copy", "spotify:artist:abc"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if p.Options.Include != catalog.IncludeAll || p.Options.Format != output.FormatJSON || !p.Options.Copy {
		t.Fatalf("unexpected parse: %+v", p.Options)
	}

	p, err = Parse([]string{"--copy", "https://tidal.com/album/1"})
	if err != nil {
		t.Fatalf("Parse album copy: %v", err)
	}
	if !p.Options.Copy || p.Options.Format != output.FormatText {
		t.Fatalf("unexpected album copy: %+v", p.Options)
	}
}

func TestRejectsBadInput(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		args        []string
		wantContain string
	}{
		{"missing link", nil, "the following required arguments were not provided"},
		{"unsupported host", []string{"https://example.com/artist/1"}, "not a Spotify or TIDAL link"},
		{"other page", []string{"https://tidal.com/playlist/abc"}, "this link does not point to an artist or an album"},
		{"spotify album", []string{"https://open.spotify.com/album/abc"}, "album links work for TIDAL only"},
		{"bad include", []string{"-i", "remixes", "spotify:artist:abc"}, "possible values: eps, singles, compilations, all"},
		{"bad country", []string{"-c", "USA", "spotify:artist:abc"}, "expected two letters, like US or DE"},
		{"json format conflict", []string{"--json", "--format", "text", "spotify:artist:abc"}, "cannot be used with"},
		{"extra arg", []string{"spotify:artist:abc", "spotify:artist:def"}, "unexpected argument"},
		{"bad color", []string{"--color", "neon", "spotify:artist:abc"}, "possible values: auto, always, never"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := Parse(tc.args)
			if err == nil {
				t.Fatalf("expected error for %v", tc.args)
			}
			if _, ok := errors.AsType[*UsageError](err); !ok {
				t.Fatalf("error %T is not *UsageError", err)
			}
			if !strings.Contains(err.Error(), tc.wantContain) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantContain)
			}
		})
	}
}

func TestHelpAndVersionFlags(t *testing.T) {
	t.Parallel()

	p, err := Parse([]string{"--help"})
	if err != nil || !p.ShowHelp {
		t.Fatalf("help parse = (%+v, %v)", p, err)
	}
	p, err = Parse([]string{"-V"})
	if err != nil || !p.ShowVersion {
		t.Fatalf("version parse = (%+v, %v)", p, err)
	}
}

func TestSetupSubcommand(t *testing.T) {
	t.Parallel()

	p, err := Parse([]string{"setup"})
	if err != nil || !p.Setup || p.ShowHelp || p.Color != style.ColorAuto {
		t.Fatalf("setup parse = (%+v, %v)", p, err)
	}
	p, err = Parse([]string{"setup", "--color", "never"})
	if err != nil || !p.Setup || p.Color != style.ColorNever {
		t.Fatalf("setup --color parse = (%+v, %v)", p, err)
	}
	p, err = Parse([]string{"setup", "--help"})
	if err != nil || !p.Setup || !p.ShowHelp {
		t.Fatalf("setup --help parse = (%+v, %v)", p, err)
	}
	if _, err = Parse([]string{"setup", "extra"}); err == nil {
		t.Fatal("expected error for extra setup argument")
	}
	if _, err = Parse([]string{"setup", "--json"}); err == nil {
		t.Fatal("expected error for unknown setup flag")
	}
}
