// Package catalog defines service-neutral types for what the providers return.
package catalog

import "strings"

// DefaultCountry is the catalog country used when neither --country nor
// COVERS_COUNTRY specifies one.
const DefaultCountry = "US"

// Service identifies a supported streaming service.
type Service string

// Supported streaming services.
const (
	ServiceSpotify Service = "spotify"
	ServiceTidal   Service = "tidal"
)

// Name returns the service's name as its owner writes it.
func (s Service) Name() string {
	switch s {
	case ServiceSpotify:
		return "Spotify"
	case ServiceTidal:
		return "TIDAL"
	default:
		return string(s)
	}
}

// String implements fmt.Stringer.
func (s Service) String() string {
	return s.Name()
}

// EnvPrefix returns the prefix of the credential environment variables,
// for example "TIDAL" for TIDAL_CLIENT_ID.
func (s Service) EnvPrefix() string {
	switch s {
	case ServiceSpotify:
		return "SPOTIFY"
	case ServiceTidal:
		return "TIDAL"
	default:
		return strings.ToUpper(string(s))
	}
}

// DeveloperDashboard returns the URL where developers register an app for credentials.
func (s Service) DeveloperDashboard() string {
	switch s {
	case ServiceSpotify:
		return "https://developer.spotify.com/dashboard"
	case ServiceTidal:
		return "https://developer.tidal.com/dashboard"
	default:
		return ""
	}
}

// CountryCode validates an ISO 3166-1 alpha-2 country code and returns it in
// upper case (e.g., "fi" -> "FI"). Catalogs and album IDs differ by country.
func CountryCode(value string) (string, bool) {
	if len(value) != 2 {
		return "", false
	}
	if !isASCIILetter(value[0]) || !isASCIILetter(value[1]) {
		return "", false
	}
	return strings.ToUpper(value), true
}

func isASCIILetter(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

// ReleaseType is the kind of release, as far as the services tell them apart.
type ReleaseType int

// Known release types.
const (
	ReleaseAlbum ReleaseType = iota
	ReleaseEP
	ReleaseSingle
	ReleaseCompilation
)

// Include selects which release types to list. Albums are always listed.
type Include struct {
	EPs          bool
	Singles      bool
	Compilations bool
}

// Common Include presets.
var (
	// IncludeAlbums lists studio and live albums only (the default).
	IncludeAlbums = Include{}
	// IncludeAll lists every release type.
	IncludeAll = Include{EPs: true, Singles: true, Compilations: true}
)

// Contains reports whether releases of type t should be listed.
func (i Include) Contains(t ReleaseType) bool {
	switch t {
	case ReleaseAlbum:
		return true
	case ReleaseEP:
		return i.EPs
	case ReleaseSingle:
		return i.Singles
	case ReleaseCompilation:
		return i.Compilations
	default:
		return false
	}
}

// Image is one rendition of a cover image.
type Image struct {
	URL    string  `json:"url"`
	Width  *uint32 `json:"width"`
	Height *uint32 `json:"height"`
}

// Area returns the pixel count, or 0 when either dimension is unknown.
func (img Image) Area() uint64 {
	if img.Width == nil || img.Height == nil {
		return 0
	}
	return uint64(*img.Width) * uint64(*img.Height)
}

// Formats records the audio formats a release is offered in, as tagged by the
// service. Only TIDAL tags releases; for Spotify every field is false.
type Formats struct {
	// Lossless is CD quality (16-bit/44.1 kHz).
	Lossless bool
	// HiRes is 24-bit audio up to 192 kHz.
	HiRes bool
	// Atmos indicates a Dolby Atmos mix.
	Atmos bool
}

// Artist is the artist a catalog belongs to.
type Artist struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Release is a release as listed by a service, before selection.
type Release struct {
	ID          string
	Title       string
	ReleaseDate string // YYYY, YYYY-MM or YYYY-MM-DD as reported by the service.
	ReleaseType ReleaseType
	URL         string
	Images      []Image
	Formats     Formats
	ByArtist    bool // False when the artist only appears on a various-artists release.
}

// Catalog holds everything a provider fetched for one artist.
type Catalog struct {
	Service  Service
	Artist   Artist
	Releases []Release
}
