// Package config loads and saves Kansi configuration and service credentials.
//
// Each setting is taken from the first of these places that has a non-empty value:
//
//  1. the process environment (TIDAL_CLIENT_ID, TIDAL_CLIENT_SECRET,
//     SPOTIFY_CLIENT_ID, SPOTIFY_CLIENT_SECRET, KANSI_COUNTRY),
//  2. config.toml in the user's config directory
//     (~/.config/kansi/config.toml on macOS and Linux, honoring
//     XDG_CONFIG_HOME; %APPDATA%\kansi\config.toml on Windows).
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/zunh-dev/kansi/internal/catalog"
)

const (
	// DirName is the directory inside the user's config directory.
	DirName = "kansi"
	// FileName is the per-user configuration filename.
	FileName = "config.toml"

	countryVariable       = "KANSI_COUNTRY"
	legacyCountryVariable = "COVERS_COUNTRY"
)

var knownVariables = [...]string{
	"SPOTIFY_CLIENT_ID",
	"SPOTIFY_CLIENT_SECRET",
	"TIDAL_CLIENT_ID",
	"TIDAL_CLIENT_SECRET",
	countryVariable,
	legacyCountryVariable,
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

// ServiceConfig holds a service's credentials inside config.toml.
type ServiceConfig struct {
	ClientID     string `toml:"client_id,omitempty"`
	ClientSecret string `toml:"client_secret,omitempty"`
}

// String implements fmt.Stringer with the secret redacted.
func (s ServiceConfig) String() string {
	return fmt.Sprintf("ServiceConfig{ClientID: %q, ClientSecret: <redacted>}", s.ClientID)
}

// GoString implements fmt.GoStringer with the secret redacted.
func (s ServiceConfig) GoString() string {
	return s.String()
}

// File represents the on-disk TOML configuration file.
type File struct {
	Country string         `toml:"country,omitempty"`
	Tidal   *ServiceConfig `toml:"tidal,omitempty"`
	Spotify *ServiceConfig `toml:"spotify,omitempty"`
}

// Service returns the ServiceConfig for service, or an empty one if absent.
func (f File) Service(service catalog.Service) ServiceConfig {
	switch service {
	case catalog.ServiceTidal:
		if f.Tidal != nil {
			return *f.Tidal
		}
	case catalog.ServiceSpotify:
		if f.Spotify != nil {
			return *f.Spotify
		}
	}
	return ServiceConfig{}
}

// MissingError reports missing client credentials with setup guidance.
type MissingError struct {
	Service    catalog.Service
	Missing    []string
	ConfigFile string
}

func (e *MissingError) Error() string {
	section := string(e.Service)
	return fmt.Sprintf(
		"missing %s credentials: %s\n\n"+
			"Run `kansi setup` to configure them, or create an app at\n"+
			"%s and put them in\n  %s\n"+
			"(or in environment variables). For example:\n\n  "+
			"[%s]\n  client_id = \"your-client-id\"\n  client_secret = \"your-client-secret\"",
		e.Service.Name(),
		strings.Join(e.Missing, ", "),
		e.Service.DeveloperDashboard(),
		configFileDisplay(e.ConfigFile),
		section,
	)
}

// InvalidCountryError reports an invalid catalog country value.
type InvalidCountryError struct {
	Value      string
	Source     string // Environment variable name or config file path.
	FromConfig bool
}

func (e *InvalidCountryError) Error() string {
	if e.FromConfig {
		return fmt.Sprintf(
			"country in %s must be a two-letter country code like FI or US, not %q\n"+
				"Edit that file or run `kansi setup`.",
			configFileDisplay(e.Source),
			e.Value,
		)
	}
	return fmt.Sprintf(
		"%s must be a two-letter country code like FI or US, not %q\n"+
			"Change it in environment variables, or run `kansi setup`.",
		e.Source,
		e.Value,
	)
}

// FileError reports an unreadable, unwritable, or malformed config.toml file.
type FileError struct {
	Action string // "read" or "write"
	Path   string
	Reason string
}

func (e *FileError) Error() string {
	action := e.Action
	if action == "" {
		action = "read"
	}
	return fmt.Sprintf("can't %s %s: %s", action, e.Path, e.Reason)
}

func configFileDisplay(path string) string {
	if path == "" {
		return "the config file"
	}
	return path
}

// LoadFile reads and validates a TOML configuration file.
// A missing file returns a zero File and nil error.
// Parse errors report only line numbers or unknown key names so secrets never leak.
func LoadFile(path string) (File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return File{}, nil
		}
		return File{}, &FileError{Action: "read", Path: path, Reason: err.Error()}
	}

	var cfg File
	meta, err := toml.Decode(string(data), &cfg)
	if err != nil {
		reason := "invalid TOML syntax"
		if pe, ok := errors.AsType[toml.ParseError](err); ok && pe.Position.Line > 0 {
			reason = fmt.Sprintf("invalid TOML on line %d", pe.Position.Line)
		}
		return File{}, &FileError{Action: "read", Path: path, Reason: reason}
	}
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		return File{}, &FileError{
			Action: "read",
			Path:   path,
			Reason: fmt.Sprintf("unknown setting %q", unknown[0].String()),
		}
	}
	return cfg, nil
}

// SaveFile atomically writes cfg as TOML to path with 0600 file permissions
// and 0700 parent directory permissions.
func SaveFile(path string, cfg File) error {
	normalized := normalizeFile(cfg)

	var buf bytes.Buffer
	buf.WriteString("# Configuration for Kansi (https://github.com/zunh-dev/kansi)\n")
	if normalized.Country != "" || normalized.Tidal != nil || normalized.Spotify != nil {
		buf.WriteByte('\n')
		if err := toml.NewEncoder(&buf).Encode(normalized); err != nil {
			return &FileError{Action: "write", Path: path, Reason: err.Error()}
		}
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return &FileError{Action: "write", Path: path, Reason: err.Error()}
	}

	tmp, err := os.CreateTemp(dir, ".config.toml.*")
	if err != nil {
		return &FileError{Action: "write", Path: path, Reason: err.Error()}
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return &FileError{Action: "write", Path: path, Reason: err.Error()}
	}
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		_ = tmp.Close()
		return &FileError{Action: "write", Path: path, Reason: err.Error()}
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return &FileError{Action: "write", Path: path, Reason: err.Error()}
	}
	if err := tmp.Close(); err != nil {
		return &FileError{Action: "write", Path: path, Reason: err.Error()}
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return &FileError{Action: "write", Path: path, Reason: err.Error()}
	}
	cleanup = false
	return nil
}

func normalizeFile(cfg File) File {
	out := File{Country: strings.TrimSpace(cfg.Country)}
	if code, ok := catalog.CountryCode(out.Country); ok {
		out.Country = code
	}
	if cfg.Tidal != nil {
		sc := ServiceConfig{
			ClientID:     strings.TrimSpace(cfg.Tidal.ClientID),
			ClientSecret: strings.TrimSpace(cfg.Tidal.ClientSecret),
		}
		if sc.ClientID != "" || sc.ClientSecret != "" {
			out.Tidal = &sc
		}
	}
	if cfg.Spotify != nil {
		sc := ServiceConfig{
			ClientID:     strings.TrimSpace(cfg.Spotify.ClientID),
			ClientSecret: strings.TrimSpace(cfg.Spotify.ClientSecret),
		}
		if sc.ClientID != "" || sc.ClientSecret != "" {
			out.Spotify = &sc
		}
	}
	return out
}

type layer struct {
	vars       map[string]string
	configPath string // Non-empty when this layer came from a TOML config file.
}

// Sources resolves credentials and settings across prioritized layers.
type Sources struct {
	layers     []layer
	ConfigFile string
}

// New returns an empty Sources.
func New() *Sources {
	return &Sources{}
}

// Standard loads variables from the process environment and then the per-user
// config.toml file.
func Standard() (*Sources, error) {
	s := New().WithVars(environmentVariables())
	if path := UserConfigFile(); path != "" {
		if _, err := s.WithFile(ReadPath(path)); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// ReadPath falls back to the pre-Kansi config only when the new file is absent.
// Setup always writes to the new path, leaving the original untouched.
func ReadPath(path string) string {
	dir := filepath.Dir(path)
	if filepath.Base(dir) != DirName || filepath.Base(path) != FileName {
		return path
	}
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		legacy := filepath.Join(filepath.Dir(dir), "album-covers", FileName)
		if _, legacyErr := os.Lstat(legacy); !errors.Is(legacyErr, fs.ErrNotExist) {
			return legacy
		}
	}
	return path
}

// Clone returns a shallow copy of Sources whose layer list can be extended
// independently.
func (s *Sources) Clone() *Sources {
	if s == nil {
		return New()
	}
	layers := make([]layer, len(s.layers))
	copy(layers, s.layers)
	return &Sources{
		layers:     layers,
		ConfigFile: s.ConfigFile,
	}
}

// WithVars appends a lower-priority environment variable map and returns s.
func (s *Sources) WithVars(vars map[string]string) *Sources {
	if len(vars) > 0 {
		s.layers = append(s.layers, layer{vars: maps.Clone(vars)})
	}
	return s
}

// WithFile loads a TOML configuration file as a lower-priority layer, if it exists.
func (s *Sources) WithFile(path string) (*Sources, error) {
	cfg, err := LoadFile(path)
	if err != nil {
		return nil, err
	}
	vars := fileToVars(cfg)
	if len(vars) > 0 {
		s.layers = append(s.layers, layer{vars: vars, configPath: path})
	}
	if s.ConfigFile == "" {
		s.ConfigFile = path
	}
	return s, nil
}

func fileToVars(cfg File) map[string]string {
	vars := make(map[string]string, 5)
	if v := strings.TrimSpace(cfg.Country); v != "" {
		vars[countryVariable] = v
	}
	if cfg.Tidal != nil {
		if v := strings.TrimSpace(cfg.Tidal.ClientID); v != "" {
			vars["TIDAL_CLIENT_ID"] = v
		}
		if v := strings.TrimSpace(cfg.Tidal.ClientSecret); v != "" {
			vars["TIDAL_CLIENT_SECRET"] = v
		}
	}
	if cfg.Spotify != nil {
		if v := strings.TrimSpace(cfg.Spotify.ClientID); v != "" {
			vars["SPOTIFY_CLIENT_ID"] = v
		}
		if v := strings.TrimSpace(cfg.Spotify.ClientSecret); v != "" {
			vars["SPOTIFY_CLIENT_SECRET"] = v
		}
	}
	return vars
}

// Credentials returns the client ID and secret for service.
func (s *Sources) Credentials(service catalog.Service) (Credentials, error) {
	idName := service.EnvPrefix() + "_CLIENT_ID"
	secretName := service.EnvPrefix() + "_CLIENT_SECRET"
	id, _, _ := s.get(idName)
	secret, _, _ := s.get(secretName)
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

// Country returns the upper-cased catalog country, or "" if unset.
func (s *Sources) Country() (string, error) {
	raw, source, fromFile := s.get(countryVariable, legacyCountryVariable)
	if raw == "" {
		return "", nil
	}
	code, ok := catalog.CountryCode(raw)
	if !ok {
		return "", &InvalidCountryError{
			Value:      raw,
			Source:     source,
			FromConfig: fromFile,
		}
	}
	return code, nil
}

func (s *Sources) get(names ...string) (value, source string, fromFile bool) {
	if s == nil {
		return "", "", false
	}
	for _, l := range s.layers {
		for _, name := range names {
			if val := l.vars[name]; val != "" {
				if l.configPath != "" {
					return val, l.configPath, true
				}
				return val, name, false
			}
		}
	}
	return "", "", false
}

// UserConfigFile returns the per-user config.toml path, or "" if no config
// directory can be determined.
//
// On macOS and Linux it uses $XDG_CONFIG_HOME/kansi/config.toml when
// XDG_CONFIG_HOME is an absolute path, otherwise ~/.config/kansi/config.toml.
// On Windows it uses %APPDATA%\kansi\config.toml.
func UserConfigFile() string {
	return userConfigFile(runtime.GOOS, os.Getenv, os.UserHomeDir)
}

func userConfigFile(goos string, getenv func(string) string, homeDir func() (string, error)) string {
	if goos == "windows" {
		if appData := getenv("APPDATA"); appData != "" {
			return filepath.Join(appData, DirName, FileName)
		}
		if dir, err := os.UserConfigDir(); err == nil && dir != "" {
			return filepath.Join(dir, DirName, FileName)
		}
		return ""
	}
	if xdg := getenv("XDG_CONFIG_HOME"); xdg != "" && filepath.IsAbs(xdg) {
		return filepath.Join(xdg, DirName, FileName)
	}
	home, err := homeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", DirName, FileName)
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
