//go:build live

// Checks against the real TIDAL and Spotify APIs. They need credentials
// (environment, ./.env, or the user's credentials file) and network access,
// so they only run when explicitly requested:
//
//	go test -tags=live -v ./internal/app -run TestLive
//	go test -tags=live -v ./internal/app -run TestLiveTidal
package app_test

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zunh-dev/album-covers/internal/app"
	"github.com/zunh-dev/album-covers/internal/cli"
	"github.com/zunh-dev/album-covers/internal/style"
)

func runLiveCovers(t *testing.T, target string) string {
	t.Helper()
	// Run from the repository root so ./.env is found just like `go run ./cmd/covers`.
	t.Chdir(filepath.Join("..", ".."))
	parsed, err := cli.Parse([]string{"--quiet", "--include", "all", "--country", "US", target})
	if err != nil {
		t.Fatalf("cli.Parse: %v", err)
	}
	cfg, err := app.StandardConfig()
	if err != nil {
		t.Fatalf("StandardConfig: %v", err)
	}
	var stdout, stderr bytes.Buffer
	err = app.Run(t.Context(), parsed.Options, cfg, app.Streams{
		Out:        &stdout,
		Err:        &stderr,
		OutPalette: style.Plain(),
		ErrPalette: style.Plain(),
	})
	if err != nil {
		t.Fatalf("app.Run(%q): %v", target, err)
	}
	return stdout.String()
}

func TestLiveTidal(t *testing.T) {
	// Tedeschi Trucks Band
	out := runLiveCovers(t, "https://tidal.com/artist/3974492/u")
	if !strings.Contains(out, "Revelator") {
		t.Errorf("expected Revelator in output:\n%s", out)
	}
	if !strings.Contains(out, "https://resources.tidal.com/images/") {
		t.Errorf("expected TIDAL image URL in output:\n%s", out)
	}
	if !strings.Contains(out, "[Hi-Res]") {
		t.Errorf("expected [Hi-Res] badge in output:\n%s", out)
	}
}

func TestLiveTidalAlbum(t *testing.T) {
	// Handel: L'Allegro, il Penseroso ed il Moderato (harmonia mundi)
	out := runLiveCovers(t, "https://tidal.com/album/300489840/u")
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 1 ||
		!strings.HasPrefix(out, "https://resources.tidal.com/images/") ||
		!strings.HasSuffix(out, "/1280x1280.jpg\n") {
		t.Fatalf("unexpected album cover output: %q", out)
	}
}

func TestLiveSpotify(t *testing.T) {
	// Radiohead (requires a Spotify app owned by a Spotify Premium account).
	out := runLiveCovers(t, "https://open.spotify.com/artist/4Z8W4fKeB5YxbusRsdQVPb")
	if !strings.Contains(out, "OK Computer") {
		t.Errorf("expected OK Computer in output:\n%s", out)
	}
	if !strings.Contains(out, "https://i.scdn.co/image/") {
		t.Errorf("expected Spotify image URL in output:\n%s", out)
	}
}
