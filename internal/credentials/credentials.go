// Package credentials resolves service client credentials and the default
// catalog country (COVERS_COUNTRY).
//
// Each variable (TIDAL_CLIENT_ID, ...) is taken from the first of these places
// that has a non-empty value:
//
//  1. the process environment,
//  2. ./.env in the current directory,
//  3. credentials.env in the user's config directory
//     (~/.config/album-covers/ on macOS and Linux, honoring XDG_CONFIG_HOME;
//     %APPDATA%\album-covers\ on Windows).
package credentials

import (
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/zunh-dev/album-covers/internal/catalog"
)

const (
	// ConfigDirName is the directory inside the user's config directory.
	ConfigDirName = "album-covers"
	// ConfigFileName is the per-user credentials filename.
	ConfigFileName = "credentials.env"

	countryVariable = "COVERS_COUNTRY"
)

var knownVariables = [...]string{
	"SPOTIFY_CLIENT_ID",
	"SPOTIFY_CLIENT_SECRET",
	"TIDAL_CLIENT_ID",
	"TIDAL_CLIENT_SECRET",
	countryVariable,
}

// Credentials holds OAuth client credentials for one service.
// Formatting methods redact ClientSecret so it is never printed or logged.
type Credentials struct {
	ClientID     string
	ClientSecret string
}

// String implements fmt.Stringer with the secret redacted.
func (c Credentials) String() string {
	return fmt.Sprintf("Credentials{ClientID: %q, ClientSecret: <redacted>}", c.ClientID)
}

// GoString implements fmt.GoStringer with the secret redacted.
func (c Credentials) GoString() string {
	return c.String()
}

// LogValue implements slog.LogValuer with the secret redacted.
func (c Credentials) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("client_id", c.ClientID),
		slog.String("client_secret", "<redacted>"),
	)
}

// MissingError reports missing client credentials with setup guidance.
type MissingError struct {
	Service    catalog.Service
	Missing    []string
	ConfigFile string
}

func (e *MissingError) Error() string {
	prefix := e.Service.EnvPrefix()
	return fmt.Sprintf(
		"missing %s credentials: %s\n\n"+
			"Create an app at %s to get them, then put them in\n  %s\n"+
			"(or in .env in the current directory, or in environment variables). For example:\n\n  "+
			"%s_CLIENT_ID=your-client-id\n  %s_CLIENT_SECRET=your-client-secret",
		e.Service.Name(),
		strings.Join(e.Missing, ", "),
		e.Service.DeveloperDashboard(),
		configFileDisplay(e.ConfigFile),
		prefix,
		prefix,
	)
}

// InvalidCountryError reports an invalid COVERS_COUNTRY value.
type InvalidCountryError struct {
	Value      string
	ConfigFile string
}

func (e *InvalidCountryError) Error() string {
	return fmt.Sprintf(
		"COVERS_COUNTRY must be a two-letter country code like FI or US, not %q\n"+
			"Change it where it is set: in environment variables, in .env in the current directory, or in\n  "+
			"%s",
		e.Value,
		configFileDisplay(e.ConfigFile),
	)
}

// FileError reports an unreadable or malformed credentials file.
type FileError struct {
	Path   string
	Reason string
}

func (e *FileError) Error() string {
	return fmt.Sprintf("can't read %s: %s", e.Path, e.Reason)
}

func configFileDisplay(path string) string {
	if path == "" {
		return "the config file"
	}
	return path
}

// Sources resolves credentials and settings across prioritized layers.
type Sources struct {
	layers     []map[string]string
	ConfigFile string
}

// New returns an empty Sources.
func New() *Sources {
	return &Sources{}
}

// Standard loads variables from the process environment, ./.env, and the user's
// credentials.env file.
func Standard() (*Sources, error) {
	s := New().WithVars(environmentVariables())
	if _, err := s.WithFile(".env"); err != nil {
		return nil, err
	}
	if path := UserConfigFile(); path != "" {
		if _, err := s.WithFile(path); err != nil {
			return nil, err
		}
		s.ConfigFile = path
	}
	return s, nil
}

// Clone returns a shallow copy of Sources whose layer list can be extended
// independently.
func (s *Sources) Clone() *Sources {
	if s == nil {
		return New()
	}
	layers := make([]map[string]string, len(s.layers))
	copy(layers, s.layers)
	return &Sources{
		layers:     layers,
		ConfigFile: s.ConfigFile,
	}
}

// WithVars appends a lower-priority variable map and returns s.
func (s *Sources) WithVars(vars map[string]string) *Sources {
	if len(vars) > 0 {
		s.layers = append(s.layers, maps.Clone(vars))
	}
	return s
}

// WithFile loads a .env-style file as a lower-priority layer, if it exists.
func (s *Sources) WithFile(path string) (*Sources, error) {
	vars, err := readEnvFile(path)
	if err != nil {
		return nil, err
	}
	return s.WithVars(vars), nil
}

// Credentials returns the client ID and secret for service.
func (s *Sources) Credentials(service catalog.Service) (Credentials, error) {
	idName := service.EnvPrefix() + "_CLIENT_ID"
	secretName := service.EnvPrefix() + "_CLIENT_SECRET"
	id := s.get(idName)
	secret := s.get(secretName)
	if id != "" && secret != "" {
		return Credentials{ClientID: id, ClientSecret: secret}, nil
	}
	var missing []string
	if id == "" {
		missing = append(missing, idName)
	}
	if secret == "" {
		missing = append(missing, secretName)
	}
	return Credentials{}, &MissingError{
		Service:    service,
		Missing:    missing,
		ConfigFile: s.ConfigFile,
	}
}

// Country returns the upper-cased catalog country from COVERS_COUNTRY, or ""
// if unset.
func (s *Sources) Country() (string, error) {
	raw := s.get(countryVariable)
	if raw == "" {
		return "", nil
	}
	code, ok := catalog.CountryCode(raw)
	if !ok {
		return "", &InvalidCountryError{
			Value:      raw,
			ConfigFile: s.ConfigFile,
		}
	}
	return code, nil
}

func (s *Sources) get(name string) string {
	if s == nil {
		return ""
	}
	for _, layer := range s.layers {
		if val := layer[name]; val != "" {
			return val
		}
	}
	return ""
}

// UserConfigFile returns the per-user credentials.env path, or "" if no config
// directory can be determined.
//
// On macOS and Linux it uses $XDG_CONFIG_HOME/album-covers/credentials.env when
// XDG_CONFIG_HOME is an absolute path, otherwise ~/.config/album-covers/credentials.env.
// On Windows it uses %APPDATA%\album-covers\credentials.env.
func UserConfigFile() string {
	return userConfigFile(runtime.GOOS, os.Getenv, os.UserHomeDir)
}

func userConfigFile(goos string, getenv func(string) string, homeDir func() (string, error)) string {
	if goos == "windows" {
		if appData := getenv("APPDATA"); appData != "" {
			return filepath.Join(appData, ConfigDirName, ConfigFileName)
		}
		if dir, err := os.UserConfigDir(); err == nil && dir != "" {
			return filepath.Join(dir, ConfigDirName, ConfigFileName)
		}
		return ""
	}
	if xdg := getenv("XDG_CONFIG_HOME"); xdg != "" && filepath.IsAbs(xdg) {
		return filepath.Join(xdg, ConfigDirName, ConfigFileName)
	}
	home, err := homeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", ConfigDirName, ConfigFileName)
}

func environmentVariables() map[string]string {
	vars := make(map[string]string, len(knownVariables))
	for _, name := range knownVariables {
		if val, ok := os.LookupEnv(name); ok {
			vars[name] = val
		}
	}
	return vars
}
