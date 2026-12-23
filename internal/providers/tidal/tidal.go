// Package tidal implements the TIDAL API v2 (JSON:API) provider.
//
// An artist link:
//
//	POST https://auth.tidal.com/v1/oauth2/token
//	GET  /v2/artists/{id}?countryCode=…&include=albums.coverArt,albums.usageRules
//	GET  /v2/artists/{id}/relationships/albums?countryCode=…&include=albums.coverArt,albums.usageRules&page[cursor]=…
//	     (repeated while there is a `next` link)
//
// An album link:
//
//	POST https://auth.tidal.com/v1/oauth2/token
//	GET  /v2/albums/{id}?countryCode=…&include=coverArt
//
// Quirks:
//   - Responses are JSON:API documents: related resources arrive in a shared
//     `included` array and are joined by `type` and `id`.
//   - `include=albums.coverArt,albums.usageRules` returns albums, their cover
//     art, and their usage rules in one response. The artist document already
//     carries the first page of albums.
//   - Pages hold 20 albums. There is no page-size parameter and no server-side
//     album-type filter (`filter[albumType]` is rejected).
//   - TIDAL allows a burst of about 10 requests before returning HTTP 429 with
//     `Retry-After`.
//   - TIDAL has no "compilation" album type. Covers go up to 1280×1280 px.
//   - A country's catalog may include copies of an album that cannot be streamed
//     there (`subscription: []` in usageRules). Copies whose usage rules do not
//     allow `STREAM` are skipped.
//   - `mediaTags` name the album's audio formats: `LOSSLESS` (16-bit/44.1 kHz),
//     `HIRES_LOSSLESS` (24-bit, up to 192 kHz), and `DOLBY_ATMOS`.
package tidal

import (
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/zunh-dev/album-covers/internal/catalog"
	"github.com/zunh-dev/album-covers/internal/credentials"
	"github.com/zunh-dev/album-covers/internal/httpclient"
	"github.com/zunh-dev/album-covers/internal/providers"
)

// includeParam requests albums plus their cover art and usage rules.
// TIDAL includes the intermediate `albums` of a nested include automatically.
const includeParam = "include=albums.coverArt,albums.usageRules"

// Endpoints returns the production TIDAL API endpoints.
func Endpoints() providers.Endpoints {
	//nolint:gosec // G101: public OAuth token endpoint URL, not a credential.
	return providers.Endpoints{
		TokenURL: "https://auth.tidal.com/v1/oauth2/token",
		APIBase:  "https://openapi.tidal.com/v2",
	}
}

// FetchCatalog fetches the artist and their streamable releases of the requested types.
func FetchCatalog(
	ctx context.Context,
	client *httpclient.Client,
	endpoints providers.Endpoints,
	creds credentials.Credentials,
	query providers.Query,
) (catalog.Catalog, error) {
	hdrs, err := authHeaders(ctx, client, endpoints, creds)
	if err != nil {
		return catalog.Catalog{}, err
	}

	artistURL := fmt.Sprintf(
		"%s/artists/%s?countryCode=%s&%s",
		endpoints.APIBase,
		url.PathEscape(query.ArtistID),
		url.QueryEscape(query.Country),
		includeParam,
	)
	var doc artistDocument
	if getErr := client.GetJSON(ctx, artistURL, hdrs, "fetching the artist", &doc); getErr != nil {
		return catalog.Catalog{}, providers.ArtistNotFound(getErr, query)
	}

	firstPage := doc.Data.Relationships.Albums
	releases, err := collect(firstPage.Data, doc.Included, query, "fetching the artist")
	if err != nil {
		return catalog.Catalog{}, err
	}

	next := nextPageURL(endpoints, firstPage.Links)
	for pages := 1; next != ""; pages++ {
		if pages == providers.MaxPages {
			return catalog.Catalog{}, &httpclient.UnexpectedResponseError{
				Service: catalog.ServiceTidal,
				Context: "fetching albums",
				Reason:  fmt.Sprintf("more than %d pages", providers.MaxPages),
			}
		}
		var page relationshipDocument
		if err := client.GetJSON(ctx, next, hdrs, "fetching albums", &page); err != nil {
			return catalog.Catalog{}, err
		}
		more, err := collect(page.Data, page.Included, query, "fetching albums")
		if err != nil {
			return catalog.Catalog{}, err
		}
		releases = append(releases, more...)
		next = nextPageURL(endpoints, page.Links)
	}

	return catalog.Catalog{
		Service: catalog.ServiceTidal,
		Artist: catalog.Artist{
			ID:   query.ArtistID,
			Name: doc.Data.Attributes.Name,
			URL:  shareLink("artist", query.ArtistID),
		},
		Releases: releases,
	}, nil
}

// FetchAlbum fetches a single TIDAL album and its still cover art.
func FetchAlbum(
	ctx context.Context,
	client *httpclient.Client,
	endpoints providers.Endpoints,
	creds credentials.Credentials,
	albumID string,
	country string,
) (catalog.Release, error) {
	hdrs, err := authHeaders(ctx, client, endpoints, creds)
	if err != nil {
		return catalog.Release{}, err
	}

	albumURL := fmt.Sprintf(
		"%s/albums/%s?countryCode=%s&include=coverArt",
		endpoints.APIBase,
		url.PathEscape(albumID),
		url.QueryEscape(country),
	)
	var doc albumDocument
	if getErr := client.GetJSON(ctx, albumURL, hdrs, "fetching the album", &doc); getErr != nil {
		if statusErr, ok := errors.AsType[*httpclient.StatusError](getErr); ok && statusErr.StatusCode == http.StatusNotFound {
			return catalog.Release{}, &providers.NotFoundError{
				Kind:    "album",
				Service: catalog.ServiceTidal,
				ID:      albumID,
				Country: country,
			}
		}
		return catalog.Release{}, getErr
	}

	artworks, err := indexArtworks(doc.Included, "fetching the album")
	if err != nil {
		return catalog.Release{}, err
	}
	return buildRelease(doc.Data.ID, doc.Data.Attributes, doc.Data.Relationships, artworks), nil
}

func authHeaders(
	ctx context.Context,
	client *httpclient.Client,
	endpoints providers.Endpoints,
	creds credentials.Credentials,
) (map[string]string, error) {
	token, err := providers.FetchAccessToken(ctx, client, endpoints.TokenURL, creds)
	if err != nil {
		return nil, err
	}
	return map[string]string{
		"Authorization": "Bearer " + token,
		"Accept":        "application/vnd.api+json",
	}, nil
}

type includedAlbum struct {
	attributes    albumAttributes
	relationships albumRelationships
}

func collect(identifiers []identifier, included []includedResource, query providers.Query, op string) ([]catalog.Release, error) {
	albumsMap := make(map[string]includedAlbum)
	artworks := make(map[string]artworkAttributes)
	usageRules := make(map[string]usageRulesAttributes)

	for _, res := range included {
		switch res.Type {
		case "albums":
			var attrs albumAttributes
			if len(res.Attributes) > 0 {
				if err := json.Unmarshal(res.Attributes, &attrs); err != nil {
					return nil, unexpectedErr(op, err)
				}
			}
			var rels albumRelationships
			if len(res.Relationships) > 0 {
				if err := json.Unmarshal(res.Relationships, &rels); err != nil {
					return nil, unexpectedErr(op, err)
				}
			}
			albumsMap[res.ID] = includedAlbum{attributes: attrs, relationships: rels}
		case "artworks":
			var attrs artworkAttributes
			if len(res.Attributes) > 0 {
				if err := json.Unmarshal(res.Attributes, &attrs); err != nil {
					return nil, unexpectedErr(op, err)
				}
			}
			artworks[res.ID] = attrs
		case "usageRules":
			var attrs usageRulesAttributes
			if len(res.Attributes) > 0 {
				if err := json.Unmarshal(res.Attributes, &attrs); err != nil {
					return nil, unexpectedErr(op, err)
				}
			}
			usageRules[res.ID] = attrs
		}
	}

	releases := make([]catalog.Release, 0, len(identifiers))
	for _, id := range identifiers {
		entry, ok := albumsMap[id.ID]
		if !ok {
			continue
		}
		if !isStreamable(entry.relationships, usageRules) {
			continue
		}
		rel := buildRelease(id.ID, entry.attributes, entry.relationships, artworks)
		if query.Include.Contains(rel.ReleaseType) {
			releases = append(releases, rel)
		}
	}
	return releases, nil
}

func indexArtworks(included []includedResource, op string) (map[string]artworkAttributes, error) {
	artworks := make(map[string]artworkAttributes)
	for _, res := range included {
		if res.Type != "artworks" {
			continue
		}
		var attrs artworkAttributes
		if len(res.Attributes) > 0 {
			if err := json.Unmarshal(res.Attributes, &attrs); err != nil {
				return nil, unexpectedErr(op, err)
			}
		}
		artworks[res.ID] = attrs
	}
	return artworks, nil
}

func unexpectedErr(op string, err error) error {
	return &httpclient.UnexpectedResponseError{
		Service: catalog.ServiceTidal,
		Context: op,
		Reason:  err.Error(),
		Err:     err,
	}
}

// isStreamable checks whether a subscriber can stream the album in the catalog
// country. An album without usage rules counts as streamable.
func isStreamable(rels albumRelationships, usageRules map[string]usageRulesAttributes) bool {
	if rels.UsageRules.Data == nil {
		return true
	}
	rules, ok := usageRules[rels.UsageRules.Data.ID]
	if !ok {
		return true
	}
	for _, usage := range rules.Subscription {
		if strings.EqualFold(usage, "STREAM") {
			return true
		}
	}
	return false
}

func buildRelease(
	id string,
	attrs albumAttributes,
	rels albumRelationships,
	artworks map[string]artworkAttributes,
) catalog.Release {
	var images []catalog.Image
	for _, artRef := range rels.CoverArt.Data {
		art, ok := artworks[artRef.ID]
		if !ok {
			continue
		}
		// Animated covers (VIDEO) are skipped; missing mediaType counts as IMAGE.
		if art.MediaType != "" && art.MediaType != "IMAGE" {
			continue
		}
		for _, file := range art.Files {
			img := catalog.Image{URL: file.Href}
			if file.Meta != nil {
				img.Width = new(file.Meta.Width)
				img.Height = new(file.Meta.Height)
			}
			images = append(images, img)
		}
	}

	return catalog.Release{
		ID:          id,
		Title:       displayTitle(attrs.Title, attrs.Version),
		ReleaseDate: attrs.ReleaseDate,
		ReleaseType: parseReleaseType(attrs.AlbumType),
		URL:         shareLink("album", id),
		Images:      images,
		Formats:     parseFormats(attrs.MediaTags),
		// An artist's albums relationship lists only their own releases.
		ByArtist: true,
	}
}

// nextPageURL resolves TIDAL's relative pagination links against APIBase and
// restores the include parameter omitted from the artist document's next link.
func nextPageURL(endpoints providers.Endpoints, l links) string {
	if l.Next == "" {
		return ""
	}
	u := l.Next
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		u = endpoints.APIBase + u
	}
	if !strings.Contains(u, "include=") {
		u += "&" + includeParam
	}
	return u
}

// shareLink builds a modern TIDAL share URL, e.g. https://tidal.com/album/17014237/u.
func shareLink(kind, id string) string {
	return fmt.Sprintf("https://tidal.com/%s/%s/u", kind, id)
}

// displayTitle appends TIDAL's separate version attribute unless already present
// in the title: "OK Computer" + "OKNOTOK" -> "OK Computer (OKNOTOK)".
func displayTitle(title, version string) string {
	v := strings.TrimSpace(version)
	if v != "" && !strings.Contains(strings.ToLower(title), strings.ToLower(v)) {
		return fmt.Sprintf("%s (%s)", title, v)
	}
	return title
}

func parseFormats(mediaTags []string) catalog.Formats {
	var f catalog.Formats
	for _, tag := range mediaTags {
		switch {
		case strings.EqualFold(tag, "LOSSLESS"):
			f.Lossless = true
		case strings.EqualFold(tag, "HIRES_LOSSLESS"):
			f.HiRes = true
		case strings.EqualFold(tag, "DOLBY_ATMOS"):
			f.Atmos = true
		}
	}
	return f
}

func parseReleaseType(albumType string) catalog.ReleaseType {
	switch {
	case strings.EqualFold(albumType, "EP"):
		return catalog.ReleaseEP
	case strings.EqualFold(albumType, "SINGLE"):
		return catalog.ReleaseSingle
	default:
		return catalog.ReleaseAlbum
	}
}

// JSON:API wire types. Unknown fields are ignored by default.

type artistDocument struct {
	Data     artistResource     `json:"data"`
	Included []includedResource `json:"included"`
}

type artistResource struct {
	Attributes    artistAttributes    `json:"attributes"`
	Relationships artistRelationships `json:"relationships"`
}

type artistAttributes struct {
	Name string `json:"name"`
}

type artistRelationships struct {
	Albums relationship `json:"albums"`
}

type relationship struct {
	Data  []identifier `json:"data"`
	Links links        `json:"links"`
}

type toOneRelationship struct {
	Data *identifier `json:"data"`
}

type albumDocument struct {
	Data     albumResource      `json:"data"`
	Included []includedResource `json:"included"`
}

type albumResource struct {
	ID            string             `json:"id"`
	Attributes    albumAttributes    `json:"attributes"`
	Relationships albumRelationships `json:"relationships"`
}

type relationshipDocument struct {
	Data     []identifier       `json:"data"`
	Included []includedResource `json:"included"`
	Links    links              `json:"links"`
}

type links struct {
	Next string `json:"next"`
}

type identifier struct {
	ID string `json:"id"`
}

type includedResource struct {
	ID            string         `json:"id"`
	Type          string         `json:"type"`
	Attributes    jsontext.Value `json:"attributes"`
	Relationships jsontext.Value `json:"relationships"`
}

type albumAttributes struct {
	Title       string   `json:"title"`
	AlbumType   string   `json:"albumType"`
	ReleaseDate string   `json:"releaseDate"`
	Version     string   `json:"version"`
	MediaTags   []string `json:"mediaTags"`
}

type albumRelationships struct {
	CoverArt   relationship      `json:"coverArt"`
	UsageRules toOneRelationship `json:"usageRules"`
}

type usageRulesAttributes struct {
	Subscription []string `json:"subscription"`
}

type artworkAttributes struct {
	MediaType string        `json:"mediaType"`
	Files     []artworkFile `json:"files"`
}

type artworkFile struct {
	Href string       `json:"href"`
	Meta *artworkSize `json:"meta"`
}

type artworkSize struct {
	Width  uint32 `json:"width"`
	Height uint32 `json:"height"`
}
