// Package spotify implements the Spotify Web API provider.
//
// Request flow:
//
//	POST https://accounts.spotify.com/api/token
//	GET  /v1/artists/{id}
//	GET  /v1/artists/{id}/albums?include_groups=…&market=…&limit=10  (follows `next`)
//
// Quirks:
//   - 10 is the documented maximum page size of the albums endpoint.
//   - market restricts results to one country's catalog, avoiding most regional duplicates.
//   - Spotify reports EPs as album_type: "single". Following Spotify's own
//     guidelines (EPs have 4–6 tracks), singles with 4 or more tracks count as EPs.
//   - Covers come in 640, 300, and 64 px renditions.
//   - There is no audio-quality information (no lossless or Dolby Atmos flags).
//   - Since February 2026, Spotify only serves Development Mode apps whose
//     owner has a Spotify Premium subscription.
package spotify

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/zunh-dev/album-covers/internal/catalog"
	"github.com/zunh-dev/album-covers/internal/credentials"
	"github.com/zunh-dev/album-covers/internal/httpclient"
	"github.com/zunh-dev/album-covers/internal/providers"
)

const pageSize = 10

// Endpoints returns the production Spotify API endpoints.
func Endpoints() providers.Endpoints {
	//nolint:gosec // G101: public OAuth token endpoint URL, not a credential.
	return providers.Endpoints{
		TokenURL: "https://accounts.spotify.com/api/token",
		APIBase:  "https://api.spotify.com/v1",
	}
}

// FetchCatalog fetches the artist and their releases of the requested types.
func FetchCatalog(
	ctx context.Context,
	client *httpclient.Client,
	endpoints providers.Endpoints,
	creds credentials.Credentials,
	query providers.Query,
) (catalog.Catalog, error) {
	token, err := providers.FetchAccessToken(ctx, client, endpoints.TokenURL, creds)
	if err != nil {
		return catalog.Catalog{}, err
	}
	headers := map[string]string{
		"Authorization": "Bearer " + token,
		"Accept":        "application/json",
	}

	artistURL := fmt.Sprintf("%s/artists/%s", endpoints.APIBase, url.PathEscape(query.ArtistID))
	var artist artistObject
	if err := client.GetJSON(ctx, artistURL, headers, "fetching the artist", &artist); err != nil {
		return catalog.Catalog{}, providers.ArtistNotFound(err, query)
	}

	next := fmt.Sprintf(
		"%s/artists/%s/albums?include_groups=%s&market=%s&limit=%d",
		endpoints.APIBase,
		url.PathEscape(query.ArtistID),
		includeGroups(query.Include),
		url.QueryEscape(query.Country),
		pageSize,
	)

	var releases []catalog.Release
	for pages := 0; next != ""; pages++ {
		if pages == providers.MaxPages {
			return catalog.Catalog{}, &httpclient.UnexpectedResponseError{
				Service: catalog.ServiceSpotify,
				Context: "fetching albums",
				Reason:  fmt.Sprintf("more than %d pages", providers.MaxPages),
			}
		}
		var page albumPage
		if err := client.GetJSON(ctx, next, headers, "fetching albums", &page); err != nil {
			return catalog.Catalog{}, err
		}
		for i := range page.Items {
			releases = append(releases, page.Items[i].toRelease(query.ArtistID))
		}
		next = page.Next
	}

	artistLink := artist.ExternalURLs.Spotify
	if artistLink == "" {
		artistLink = "https://open.spotify.com/artist/" + query.ArtistID
	}

	return catalog.Catalog{
		Service: catalog.ServiceSpotify,
		Artist: catalog.Artist{
			ID:   query.ArtistID,
			Name: artist.Name,
			URL:  artistLink,
		},
		Releases: releases,
	}, nil
}

// includeGroups maps Include onto Spotify's include_groups parameter.
// EPs and singles share Spotify's "single" group.
func includeGroups(include catalog.Include) string {
	singles := include.EPs || include.Singles
	switch {
	case singles && include.Compilations:
		return "album,single,compilation"
	case singles:
		return "album,single"
	case include.Compilations:
		return "album,compilation"
	default:
		return "album"
	}
}

type externalURLs struct {
	Spotify string `json:"spotify"`
}

type artistObject struct {
	Name         string       `json:"name"`
	ExternalURLs externalURLs `json:"external_urls"`
}

type albumPage struct {
	Items []albumObject `json:"items"`
	Next  string        `json:"next"`
}

type albumObject struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	AlbumType    string          `json:"album_type"`
	TotalTracks  uint32          `json:"total_tracks"`
	ReleaseDate  string          `json:"release_date"`
	Images       []catalog.Image `json:"images"`
	Artists      []artistRef     `json:"artists"`
	ExternalURLs externalURLs    `json:"external_urls"`
}

type artistRef struct {
	ID string `json:"id"`
}

func (a albumObject) toRelease(artistID string) catalog.Release {
	rt := catalog.ReleaseAlbum
	switch {
	case strings.EqualFold(a.AlbumType, "compilation"):
		rt = catalog.ReleaseCompilation
	case strings.EqualFold(a.AlbumType, "single") && a.TotalTracks >= 4:
		rt = catalog.ReleaseEP
	case strings.EqualFold(a.AlbumType, "single"):
		rt = catalog.ReleaseSingle
	}

	byArtist := false
	for _, ref := range a.Artists {
		if ref.ID == artistID {
			byArtist = true
			break
		}
	}

	albumLink := a.ExternalURLs.Spotify
	if albumLink == "" {
		albumLink = "https://open.spotify.com/album/" + a.ID
	}

	return catalog.Release{
		ID:          a.ID,
		Title:       a.Name,
		ReleaseDate: a.ReleaseDate,
		ReleaseType: rt,
		URL:         albumLink,
		Images:      a.Images,
		ByArtist:    byArtist,
	}
}
