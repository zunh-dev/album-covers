package credentials

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zunh-dev/album-covers/internal/catalog"
)

func TestEarlierSourcesWinAndEmptyCountsAsMissing(t *testing.T) {
	t.Parallel()

	sources := New().
		WithVars(map[string]string{
			"TIDAL_CLIENT_ID":     "from-env",
			"TIDAL_CLIENT_SECRET": "",
		}).
		WithVars(map[string]string{
			"TIDAL_CLIENT_ID":     "from-file",
			"TIDAL_CLIENT_SECRET": "secret-from-file",
		})

	creds, err := sources.Credentials(catalog.ServiceTidal)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if creds.ClientID != "from-env" || creds.ClientSecret != "secret-from-file" {
		t.Fatalf("got %+v", creds)
	}
}

func TestMissingCredentialsExplainWhatToSetAndWhere(t *testing.T) {
	t.Parallel()

	sources := New().WithVars(map[string]string{"SPOTIFY_CLIENT_ID": "id"})
	sources.ConfigFile = "/home/me/.config/album-covers/credentials.env"

	_, err := sources.Credentials(catalog.ServiceSpotify)
	if err == nil {
		t.Fatal("expected error")
	}
	want := "missing Spotify credentials: SPOTIFY_CLIENT_SECRET\n\n" +
		"Create an app at https://developer.spotify.com/dashboard to get them, then put them in\n  " +
		"/home/me/.config/album-covers/credentials.env\n" +
		"(or in .env in the current directory, or in environment variables). For example:\n\n  " +
		"SPOTIFY_CLIENT_ID=your-client-id\n  SPOTIFY_CLIENT_SECRET=your-client-secret"
	if err.Error() != want {
		t.Fatalf("got:\n%s\n\nwant:\n%s", err.Error(), want)
	}

	_, err = New().Credentials(catalog.ServiceTidal)
	if err == nil || !strings.HasPrefix(err.Error(), "missing TIDAL credentials: TIDAL_CLIENT_ID, TIDAL_CLIENT_SECRET\n") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCountryOptionalAndUpperCased(t *testing.T) {
	t.Parallel()

	if got, err := New().Country(); err != nil || got != "" {
		t.Fatalf("empty sources Country = (%q, %v)", got, err)
	}
	empty := New().WithVars(map[string]string{"COVERS_COUNTRY": ""})
	if got, err := empty.Country(); err != nil || got != "" {
		t.Fatalf("blank Country = (%q, %v)", got, err)
	}
	finland := New().
		WithVars(map[string]string{"COVERS_COUNTRY": "fi"}).
		WithVars(map[string]string{"COVERS_COUNTRY": "SE"})
	if got, err := finland.Country(); err != nil || got != "FI" {
		t.Fatalf("Country = (%q, %v), want FI", got, err)
	}
}

func TestBadCountrySaysWhatToSetAndWhere(t *testing.T) {
	t.Parallel()

	sources := New().WithVars(map[string]string{"COVERS_COUNTRY": "Finland"})
	sources.ConfigFile = "/home/me/.config/album-covers/credentials.env"

	_, err := sources.Country()
	want := "COVERS_COUNTRY must be a two-letter country code like FI or US, not \"Finland\"\n" +
		"Change it where it is set: in environment variables, in .env in the current directory, or in\n  " +
		"/home/me/.config/album-covers/credentials.env"
	if err == nil || err.Error() != want {
		t.Fatalf("got:\n%v\n\nwant:\n%s", err, want)
	}
}

func TestReadsEnvFilesAndIgnoresMissingOnes(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "credentials.env")
	content := "# comment\nexport TIDAL_CLIENT_ID=abc\nTIDAL_CLIENT_SECRET='s3cr=t' # inline comment\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	sources, err := New().WithFile(path)
	if err != nil {
		t.Fatalf("WithFile existing: %v", err)
	}
	sources, err = sources.WithFile(filepath.Join(dir, "missing.env"))
	if err != nil {
		t.Fatalf("WithFile missing: %v", err)
	}

	creds, err := sources.Credentials(catalog.ServiceTidal)
	if err != nil {
		t.Fatalf("Credentials: %v", err)
	}
	if creds != (Credentials{ClientID: "abc", ClientSecret: "s3cr=t"}) {
		t.Fatalf("got %+v", creds)
	}
}

func TestParseDoubleQuotedAndEscapes(t *testing.T) {
	t.Parallel()

	vars, err := parseDotEnv("SPOTIFY_CLIENT_ID=\"id#1\" # note\nSPOTIFY_CLIENT_SECRET=\"a\\\"b\\\\c\"\n")
	if err != nil {
		t.Fatalf("parseDotEnv: %v", err)
	}
	if vars["SPOTIFY_CLIENT_ID"] != "id#1" || vars["SPOTIFY_CLIENT_SECRET"] != `a"b\c` {
		t.Fatalf("unexpected vars: %+v", vars)
	}
}

func TestMalformedFileReportsLineNumberWithoutContent(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "bad.env")
	if err := os.WriteFile(path, []byte("TIDAL_CLIENT_ID=abc\nTIDAL_CLIENT_SECRET hunter2\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := New().WithFile(path)
	if err == nil {
		t.Fatal("expected error")
	}
	want := fmt.Sprintf("can't read %s: line 2 is not in KEY=value form", path)
	if err.Error() != want {
		t.Fatalf("got %q, want %q", err.Error(), want)
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("error leaked secret: %q", err.Error())
	}
}

func TestFormattingHidesSecret(t *testing.T) {
	t.Parallel()

	creds := Credentials{ClientID: "id", ClientSecret: "hunter2"}
	for _, formatted := range []string{
		creds.String(),
		creds.GoString(),
		fmt.Sprintf("%#v", creds),
		creds.LogValue().String(),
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
	wantDarwin := filepath.Join(base, ".config", "album-covers", "credentials.env")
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
	wantXDG := filepath.Join(xdg, "album-covers", "credentials.env")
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
	wantWin := filepath.Join(appData, "album-covers", "credentials.env")
	if gotWin != wantWin {
		t.Errorf("windows = %q, want %q", gotWin, wantWin)
	}
}
