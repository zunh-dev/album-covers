// End-to-end tests of the real compiled covers binary: arguments, exit codes,
// interactive setup, and user-facing messages. Nothing here touches the network.
package main_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var testBinary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "covers-bin-test-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "mktemp: %v\n", err)
		os.Exit(1)
	}

	name := "covers"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	testBinary = filepath.Join(dir, name)

	build := exec.CommandContext(context.Background(), "go", "build", "-ldflags", "-X github.com/zunh-dev/album-covers/internal/version.Version=0.5.0-test", "-o", testBinary, ".")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "go build failed: %v\n%s\n", err, out)
		_ = os.RemoveAll(dir)
		os.Exit(1)
	}

	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func configPathFor(home string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(home, "AppData", "album-covers", "config.toml")
	}
	return filepath.Join(home, ".config", "album-covers", "config.toml")
}

func runBinary(t *testing.T, home, stdin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), testBinary, args...)
	cmd.Dir = home
	// Isolated environment with no credentials anywhere.
	cmd.Env = []string{
		"HOME=" + home,
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"USERPROFILE=" + home,
		"APPDATA=" + filepath.Join(home, "AppData"),
	}
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf

	err := cmd.Run()
	if err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("exec failed: %v", err)
		}
	}
	return outBuf.String(), errBuf.String(), code
}

func TestHelpShowsUsageSetupExamplesAndCredentials(t *testing.T) {
	t.Parallel()

	stdout, stderr, code := runBinary(t, t.TempDir(), "", "--help")
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
	for _, want := range []string{
		"Usage: covers [OPTIONS] <LINK>",
		"covers setup",
		"Examples:",
		"config.toml",
		"TIDAL_CLIENT_ID",
		"COVERS_COUNTRY",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("--help missing %q:\n%s", want, stdout)
		}
	}
}

func TestVersion(t *testing.T) {
	t.Parallel()

	stdout, stderr, code := runBinary(t, t.TempDir(), "", "--version")
	if code != 0 || stderr != "" || stdout != "covers 0.5.0-test\n" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestMissingLinkIsUsageError(t *testing.T) {
	t.Parallel()

	_, stderr, code := runBinary(t, t.TempDir(), "")
	if code != 2 || !strings.Contains(stderr, "the following required arguments were not provided") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func TestLinksToOtherPagesAreUsageErrors(t *testing.T) {
	t.Parallel()

	_, stderr, code := runBinary(t, t.TempDir(), "", "https://tidal.com/browse/track/77646169")
	if code != 2 || !strings.Contains(stderr, "this link does not point to an artist or an album") {
		t.Fatalf("track link: code=%d stderr=%q", code, stderr)
	}

	_, stderr, code = runBinary(t, t.TempDir(), "", "https://open.spotify.com/album/5xlOpJPst87BgM2kNLXCTC")
	if code != 2 || !strings.Contains(stderr, "album links work for TIDAL only") {
		t.Fatalf("spotify album: code=%d stderr=%q", code, stderr)
	}
}

func TestBadOptionValuesAreUsageErrors(t *testing.T) {
	t.Parallel()

	_, stderr, code := runBinary(t, t.TempDir(), "", "--country", "USA", "https://tidal.com/artist/1")
	if code != 2 || !strings.Contains(stderr, "expected two letters, like US or DE") {
		t.Fatalf("bad country: code=%d stderr=%q", code, stderr)
	}

	_, stderr, code = runBinary(t, t.TempDir(), "", "--include", "remixes", "https://tidal.com/artist/1")
	if code != 2 || !strings.Contains(stderr, "possible values: eps, singles, compilations, all") {
		t.Fatalf("bad include: code=%d stderr=%q", code, stderr)
	}
}

func TestMissingCredentialsSaySetupAndConfigToml(t *testing.T) {
	t.Parallel()

	stdout, stderr, code := runBinary(t, t.TempDir(), "", "https://tidal.com/artist/3974492/u")
	if code != 1 || stdout != "" ||
		!strings.HasPrefix(stderr, "error: missing TIDAL credentials: TIDAL_CLIENT_ID, TIDAL_CLIENT_SECRET") ||
		!strings.Contains(stderr, "covers setup") ||
		!strings.Contains(stderr, "https://developer.tidal.com/dashboard") ||
		!strings.Contains(stderr, "config.toml") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestAlbumLinksNeedTidalCredentials(t *testing.T) {
	t.Parallel()

	stdout, stderr, code := runBinary(t, t.TempDir(), "", "https://tidal.com/album/300489840/u")
	if code != 1 || stdout != "" || !strings.HasPrefix(stderr, "error: missing TIDAL credentials") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestBadCountryInConfigTomlIsReported(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	cfgPath := configPathFor(home)
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("country = \"Finland\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	stdout, stderr, code := runBinary(t, home, "", "https://tidal.com/artist/1")
	if code != 1 || stdout != "" ||
		!strings.Contains(stderr, "must be a two-letter country code like FI or US, not \"Finland\"") ||
		!strings.Contains(stderr, "config.toml") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestMalformedConfigTomlIsReportedWithoutSecrets(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	cfgPath := configPathFor(home)
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("[tidal]\nclient_secret = hunter2\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, stderr, code := runBinary(t, home, "", "https://tidal.com/artist/1")
	if code != 1 || !strings.Contains(stderr, "config.toml: invalid TOML on line 2") || strings.Contains(stderr, "hunter2") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func TestSetupCommandWritesConfigToml(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	stdout, stderr, code := runBinary(t, home, "FI\nmy-id\nmy-secret\n\n\n", "setup")
	if code != 0 || stderr != "" || !strings.Contains(stdout, "Saved ") {
		t.Fatalf("setup failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	cfgPath := configPathFor(home)
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("config.toml not created at %s: %v", cfgPath, err)
	}
	text := string(data)
	for _, want := range []string{`country = "FI"`, `[tidal]`, `client_id = "my-id"`, `client_secret = "my-secret"`} {
		if !strings.Contains(text, want) {
			t.Errorf("config.toml missing %q:\n%s", want, text)
		}
	}
}

func TestSetupHelp(t *testing.T) {
	t.Parallel()

	stdout, stderr, code := runBinary(t, t.TempDir(), "", "setup", "--help")
	if code != 0 || stderr != "" || !strings.Contains(stdout, "Usage: covers setup [OPTIONS]") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}
