// Package link recognizes artist and TIDAL album links.
//
// Accepted forms (the scheme is optional; query strings and fragments are ignored):
//
//   - Spotify artist: https://open.spotify.com/artist/<id>,
//     https://open.spotify.com/intl-de/artist/<id>, spotify:artist:<id>
//   - TIDAL artist: https://tidal.com/artist/<id>,
//     https://tidal.com/browse/artist/<id>, https://listen.tidal.com/artist/<id>
//   - TIDAL album: https://tidal.com/album/<id>,
//     https://tidal.com/browse/album/<id>, https://listen.tidal.com/album/<id>
//
// Spotify IDs are base-62 strings; TIDAL IDs are decimal numbers. Spotify album
// links are recognized only to report that they aren't supported.
package link

import (
	"errors"
	"strings"

	"github.com/zunh-dev/album-covers/internal/catalog"
)

// Examples lists sample links shown in error messages.
const Examples = "https://tidal.com/artist/3974492, https://tidal.com/album/6674220 " +
	"or https://open.spotify.com/artist/4Z8W4fKeB5YxbusRsdQVPb"

// Link parsing errors, written for end users.
var (
	ErrUnsupported     = errors.New("not a Spotify or TIDAL link (try something like " + Examples + ")")
	ErrUnsupportedPage = errors.New("this link does not point to an artist or an album (try something like " + Examples + ")")
	ErrSpotifyAlbum    = errors.New("album links work for TIDAL only; for Spotify, use the artist's link (like https://open.spotify.com/artist/4Z8W4fKeB5YxbusRsdQVPb)")
	ErrInvalidID       = errors.New("the ID in this link looks malformed")
)

// Kind identifies what a parsed link points to.
type Kind int

// Link kinds.
const (
	KindArtist Kind = iota
	KindTidalAlbum
)

// Link is a validated artist or TIDAL album target.
type Link struct {
	Kind    Kind
	Service catalog.Service
	ID      string
}

// Parse parses a Spotify or TIDAL artist link, or a TIDAL album link.
func Parse(input string) (Link, error) {
	text := strings.TrimSpace(input)

	var (
		service catalog.Service
		page    string
		id      string
	)

	if rest, ok := strings.CutPrefix(text, "spotify:"); ok {
		var found bool
		page, id, found = strings.Cut(rest, ":")
		if !found {
			return Link{}, ErrUnsupportedPage
		}
		service = catalog.ServiceSpotify
	} else {
		host, path := splitURL(text)
		switch {
		case strings.EqualFold(host, "open.spotify.com"):
			service = catalog.ServiceSpotify
		case strings.EqualFold(host, "tidal.com"),
			strings.EqualFold(host, "www.tidal.com"),
			strings.EqualFold(host, "listen.tidal.com"):
			service = catalog.ServiceTidal
		default:
			return Link{}, ErrUnsupported
		}

		var segments []string
		for seg := range strings.SplitSeq(path, "/") {
			if seg != "" {
				segments = append(segments, seg)
			}
		}
		if len(segments) == 0 {
			return Link{}, ErrUnsupportedPage
		}
		// Skip locale prefixes ("/intl-de/artist/...") and TIDAL's older "/browse/artist/...".
		idx := 0
		if strings.HasPrefix(segments[idx], "intl-") || segments[idx] == "browse" {
			idx++
		}
		if idx >= len(segments) {
			return Link{}, ErrUnsupportedPage
		}
		page = segments[idx]
		if idx+1 < len(segments) {
			id = segments[idx+1]
		}
	}

	switch {
	case page == "artist":
		if !validID(service, id) {
			return Link{}, ErrInvalidID
		}
		return Link{Kind: KindArtist, Service: service, ID: id}, nil
	case service == catalog.ServiceTidal && page == "album":
		if !validID(service, id) {
			return Link{}, ErrInvalidID
		}
		return Link{Kind: KindTidalAlbum, Service: catalog.ServiceTidal, ID: id}, nil
	case service == catalog.ServiceSpotify && page == "album":
		return Link{}, ErrSpotifyAlbum
	default:
		return Link{}, ErrUnsupportedPage
	}
}

func validID(service catalog.Service, id string) bool {
	if id == "" {
		return false
	}
	for i := range len(id) {
		c := id[i]
		switch service {
		case catalog.ServiceSpotify:
			if !isASCIIAlnum(c) {
				return false
			}
		case catalog.ServiceTidal:
			if c < '0' || c > '9' {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func isASCIIAlnum(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

// splitURL splits a URL (with or without scheme) into host and path, dropping
// userinfo, port, query, and fragment.
func splitURL(text string) (host, path string) {
	rest := text
	if _, after, ok := strings.Cut(text, "://"); ok {
		rest = after
	}
	if i := strings.IndexAny(rest, "?#"); i >= 0 {
		rest = rest[:i]
	}
	authority, path, _ := strings.Cut(rest, "/")
	host = authority
	if i := strings.LastIndexByte(host, '@'); i >= 0 {
		host = host[i+1:]
	}
	host, _, _ = strings.Cut(host, ":")
	return host, path
}
