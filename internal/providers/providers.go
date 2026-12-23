// Package providers implements OAuth 2.0 client-credentials authentication and
// shared types for the streaming service providers (Spotify and TIDAL).
package providers

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/zunh-dev/album-covers/internal/catalog"
	"github.com/zunh-dev/album-covers/internal/credentials"
	"github.com/zunh-dev/album-covers/internal/httpclient"
)

// MaxPages bounds pagination link following in case a service loops forever.
const MaxPages = 500

// Query specifies which artist catalog to fetch.
type Query struct {
	ArtistID string
	// Country is an upper-case ISO 3166-1 alpha-2 catalog country code.
	Country string
	Include catalog.Include
}

// Endpoints configures the OAuth token URL and API base URL for one service.
type Endpoints struct {
	TokenURL string
	APIBase  string // Without a trailing slash.
}

// InvalidCredentialsError reports that the service rejected client credentials.
type InvalidCredentialsError struct {
	Service catalog.Service
	Detail  string
}

func (e *InvalidCredentialsError) Error() string {
	prefix := e.Service.EnvPrefix()
	return fmt.Sprintf(
		"%s did not accept the client credentials: %s\nCheck %s_CLIENT_ID and %s_CLIENT_SECRET.",
		e.Service.Name(), e.Detail, prefix, prefix,
	)
}

// NotFoundError reports a missing artist or album in the requested country's catalog.
type NotFoundError struct {
	Kind    string // "artist" or "album"
	Service catalog.Service
	ID      string
	Country string
}

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("%s has no %s with ID %s (catalog country: %s)", e.Service.Name(), e.Kind, e.ID, e.Country)
}

// FetchAccessToken runs the OAuth 2.0 client-credentials grant (RFC 6749 §4.4)
// and returns the bearer access token.
func FetchAccessToken(ctx context.Context, client *httpclient.Client, tokenURL string, creds credentials.Credentials) (string, error) {
	const op = "requesting an access token"

	pair := creds.ClientID + ":" + creds.ClientSecret
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(pair))
	headers := map[string]string{
		"Authorization": auth,
		"Accept":        "application/json",
	}
	form := url.Values{"grant_type": {"client_credentials"}}

	resp, err := client.PostForm(ctx, tokenURL, headers, form, op)
	if err != nil {
		return "", err
	}
	switch {
	case resp.IsSuccess():
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized:
		// OAuth servers answer 400 ("invalid_client") or 401 to bad credentials.
		return "", &InvalidCredentialsError{
			Service: client.Service(),
			Detail:  httpclient.ErrorDetail(string(resp.Body)),
		}
	default:
		return "", client.StatusError(resp, op)
	}

	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := client.Decode(resp.Body, op, &token); err != nil {
		return "", err
	}
	if token.AccessToken == "" {
		return "", &httpclient.UnexpectedResponseError{
			Service: client.Service(),
			Context: op,
			Reason:  "the access token is empty",
		}
	}
	return token.AccessToken, nil
}

// ArtistNotFound converts a 404 StatusError into a NotFoundError for the queried artist.
func ArtistNotFound(err error, query Query) error {
	if statusErr, ok := errors.AsType[*httpclient.StatusError](err); ok && statusErr.StatusCode == http.StatusNotFound {
		return &NotFoundError{
			Kind:    "artist",
			Service: statusErr.Service,
			ID:      query.ArtistID,
			Country: query.Country,
		}
	}
	return err
}
