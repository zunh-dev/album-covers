package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/zunh-dev/kansi/internal/catalog"
)

func TestEarlierSourcesWinAndEmptyCountsAsMissing(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `
[tidal]
client_id = "from-file"
client_secret = "secret-from-file"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	sources, err := New().
		WithVars(map[string]string{
			"TIDAL_CLIENT_ID":     "from-env",
			"TIDAL_CLIENT_SECRET": "",
		}).
		WithFile(path)
	if err != nil {
		t.Fatalf("WithFile: %v", err)
	}

	creds, err := sources.Credentials(catalog.ServiceTidal)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if creds.ClientID != "from-env" || creds.ClientSecret != "secret-from-file" {
		t.Fatalf("got %+v", creds)
	}
}

func TestMissingCredentialsExplainSetupAndConfigFile(t *testing.T) {
	t.Parallel()

	sources := New().WithVars(map[string]string{"SPOTIFY_CLIENT_ID": "id"})
	sources.ConfigFile = "/home/me/.config/kansi/config.toml"

	_, err := sources.Credentials(catalog.ServiceSpotify)
	if err == nil {
		t.Fatal("expected error")
	}
	want := "missing Spotify credentials: SPOTIFY_CLIENT_SECRET\n\n" +
		"Run `kansi setup` to configure them, or create an app at\n" +
		"https://developer.spotify.com/dashboard and put them in\n  " +
		"/home/me/.config/kansi/config.toml\n" +
		"(or in environment variables). For example:\n\n  " +
		"[spotify]\n  client_id = \"your-client-id\"\n  client_secret = \"your-client-secret\""
	if err.Error() != want {
		t.Fatalf("got:\n%s\n\nwant:\n%s", err.Error(), want)
	}

	_, err = New().Credentials(catalog.ServiceTidal)
	if err == nil || !strings.HasPrefix(err.Error(), "missing TIDAL credentials: TIDAL_CLIENT_ID, TIDAL_CLIENT_SECRET\n") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCountryOptionalUpperCasedAndErrorSources(t *testing.T) {
	t.Parallel()

	if got, err := New().Country(); err != nil || got != "" {
		t.Fatalf("empty sources Country = (%q, %v)", got, err)
	}

	// Env var wins over config.toml and is upper-cased.
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("country = \"SE\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sources, err := New().WithVars(map[string]string{"KANSI_COUNTRY": "fi"}).WithFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, countryErr := sources.Country(); countryErr != nil || got != "FI" {
		t.Fatalf("Country = (%q, %v), want FI", got, countryErr)
	}

	// Bad env var points at KANSI_COUNTRY.
	_, err = New().WithVars(map[string]string{"KANSI_COUNTRY": "Finland"}).Country()
	wantEnv := "KANSI_COUNTRY must be a two-letter country code like FI or US, not \"Finland\"\n" +
		"Change it in environment variables, or run `kansi setup`."
	if err == nil || err.Error() != wantEnv {
		t.Fatalf("env error:\n%v\n\nwant:\n%s", err, wantEnv)
	}

	// Bad config.toml country points at config.toml.
	badPath := filepath.Join(t.TempDir(), "config.toml")
	if writeErr := os.WriteFile(badPath, []byte("country = \"Finland\"\n"), 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	badSources, err := New().WithFile(badPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = badSources.Country()
	wantFile := fmt.Sprintf(
		"country in %s must be a two-letter country code like FI or US, not \"Finland\"\nEdit that file or run `kansi setup`.",
		badPath,
	)
	if err == nil || err.Error() != wantFile {
		t.Fatalf("file error:\n%v\n\nwant:\n%s", err, wantFile)
	}
}

func TestNorwayCodeStaysStringInTOML(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("country = \"NO\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sources, err := New().WithFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := sources.Country()
	if err != nil || got != "NO" {
		t.Fatalf("Norway Country = (%q, %v), want NO", got, err)
	}
}

func TestSaveAndLoadRoundTripAndPermissions(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "nested", "config.toml")
	in := File{
		Country: "fi",
		Tidal: &ServiceConfig{
			ClientID:     " tidal-id ",
			ClientSecret: "tidal-secret",
		},
		Spotify: &ServiceConfig{}, // Empty section must be omitted.
	}
	if err := SaveFile(path, in); err != nil {
		t.Fatalf("SaveFile: %v", err)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("file mode = %o, want 600", mode)
		}
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "[spotify]") {
		t.Fatalf("empty spotify section should be omitted:\n%s", raw)
	}

	got, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	want := File{
		Country: "FI",
		Tidal: &ServiceConfig{
			ClientID:     "tidal-id",
			ClientSecret: "tidal-secret",
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("round-trip mismatch (-want +got):\n%s", diff)
	}
}

func TestMalformedAndUnknownSettingsHideSecrets(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	badSyntax := filepath.Join(dir, "bad.toml")
	if err := os.WriteFile(badSyntax, []byte("[tidal]\nclient_secret = hunter2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadFile(badSyntax)
	wantSyntax := fmt.Sprintf("can't read %s: invalid TOML on line 2", badSyntax)
	if err == nil || err.Error() != wantSyntax {
		t.Fatalf("syntax err = %v, want %q", err, wantSyntax)
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("error leaked secret: %q", err.Error())
	}

	unknownKey := filepath.Join(dir, "unknown.toml")
	if writeErr := os.WriteFile(unknownKey, []byte("[tidal]\nclint_secret = \"hunter2\"\n"), 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	_, err = LoadFile(unknownKey)
	wantUnknown := fmt.Sprintf("can't read %s: unknown setting \"tidal.clint_secret\"", unknownKey)
	if err == nil || err.Error() != wantUnknown {
		t.Fatalf("unknown key err = %v, want %q", err, wantUnknown)
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("unknown key error leaked secret: %q", err.Error())
	}
}

func TestFormattingHidesSecret(t *testing.T) {
	t.Parallel()

	creds := Credentials{ClientID: "id", ClientSecret: "hunter2"}
	sc := ServiceConfig{ClientID: "id", ClientSecret: "hunter2"}
	for _, formatted := range []string{
		creds.String(),
		creds.GoString(),
		fmt.Sprintf("%#v", creds),
		creds.LogValue().String(),
		sc.String(),
		sc.GoString(),
	} {
		if strings.Contains(formatted, "hunter2") {
			t.Errorf("secret leaked in %q", formatted)
		}
	}
}

func TestUserConfigFilePaths(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	home := func() (string, error) { return base, nil }

	gotDarwin := userConfigFile("darwin", func(string) string { return "" }, home)
	wantDarwin := filepath.Join(base, ".config", "kansi", "config.toml")
	if gotDarwin != wantDarwin {
		t.Errorf("darwin default = %q, want %q", gotDarwin, wantDarwin)
	}

	xdg := filepath.Join(base, "custom-xdg")
	gotXDG := userConfigFile("linux", func(k string) string {
		if k == "XDG_CONFIG_HOME" {
			return xdg
		}
		return ""
	}, home)
	wantXDG := filepath.Join(xdg, "kansi", "config.toml")
	if gotXDG != wantXDG {
		t.Errorf("linux XDG = %q, want %q", gotXDG, wantXDG)
	}

	appData := filepath.Join(base, "AppData", "Roaming")
	gotWin := userConfigFile("windows", func(k string) string {
		if k == "APPDATA" {
			return appData
		}
		return ""
	}, home)
	wantWin := filepath.Join(appData, "kansi", "config.toml")
	if gotWin != wantWin {
		t.Errorf("windows = %q, want %q", gotWin, wantWin)
	}
}

func TestLegacyCountryVariable(t *testing.T) {
	t.Parallel()

	const old = "COVERS_COUNTRY"
	for _, tc := range []struct{ current, legacy, want string }{
		{"", "fi", "FI"},
		{"de", "fi", "DE"},
	} {
		s := New().WithVars(map[string]string{"KANSI_COUNTRY": tc.current, old: tc.legacy})
		if got, err := s.Country(); err != nil || got != tc.want {
			t.Errorf("Country() = (%q, %v), want %q", got, err, tc.want)
		}
	}
	_, err := New().WithVars(map[string]string{old: "Finland"}).Country()
	if err == nil || !strings.HasPrefix(err.Error(), old+" ") {
		t.Errorf("expected error naming legacy variable, got %v", err)
	}
}
