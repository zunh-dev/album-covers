package setup

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/zunh-dev/album-covers/internal/config"
	"github.com/zunh-dev/album-covers/internal/style"
)

func TestSetupCreatesConfigWithRestrictedPermissions(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "album-covers", "config.toml")
	input := strings.Join([]string{
		"fi",
		"tidal-id",
		"tidal-secret",
		"",
		"",
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := Run(strings.NewReader(input), &out, path, style.Plain()); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("mode = %o, want 600", mode)
		}
	}

	got, err := config.LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	want := config.File{
		Country: "FI",
		Tidal: &config.ServiceConfig{
			ClientID:     "tidal-id",
			ClientSecret: "tidal-secret",
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("saved config mismatch (-want +got):\n%s", diff)
	}
	if !strings.Contains(out.String(), "Saved "+path) {
		t.Fatalf("missing confirmation in output:\n%s", out.String())
	}
}

func TestSetupPreservesExistingValuesAndHidesSecrets(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.toml")
	initial := config.File{
		Country: "FI",
		Tidal: &config.ServiceConfig{
			ClientID:     "old-tidal-id",
			ClientSecret: "super-secret-value",
		},
	}
	if err := config.SaveFile(path, initial); err != nil {
		t.Fatal(err)
	}

	// Keep country and TIDAL credentials, add Spotify.
	input := strings.Join([]string{
		"",
		"",
		"",
		"spot-id",
		"spot-secret",
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := Run(strings.NewReader(input), &out, path, style.Plain()); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if strings.Contains(out.String(), "super-secret-value") {
		t.Fatalf("output leaked existing secret:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "Client Secret [set]:") {
		t.Fatalf("expected [set] hint in output:\n%s", out.String())
	}

	got, err := config.LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := config.File{
		Country: "FI",
		Tidal: &config.ServiceConfig{
			ClientID:     "old-tidal-id",
			ClientSecret: "super-secret-value",
		},
		Spotify: &config.ServiceConfig{
			ClientID:     "spot-id",
			ClientSecret: "spot-secret",
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("updated config mismatch (-want +got):\n%s", diff)
	}
}

func TestSetupRepromptsOnInvalidCountry(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.toml")
	input := "Finland\nde\n\n\n\n\n"

	var out bytes.Buffer
	if err := Run(strings.NewReader(input), &out, path, style.Plain()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(out.String(), "Expected two letters, like FI or US.") {
		t.Fatalf("missing validation prompt:\n%s", out.String())
	}
	got, err := config.LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Country != "DE" {
		t.Fatalf("country = %q, want DE", got.Country)
	}
}

func TestSetupEOFLeavesConfigUntouched(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.toml")
	var out bytes.Buffer
	err := Run(strings.NewReader("FI\n"), &out, path, style.Plain())
	if !errors.Is(err, ErrCancelled) {
		t.Fatalf("err = %v, want ErrCancelled", err)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("cancelled setup should not create file: %v", statErr)
	}
}
