package providers

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zunh-dev/album-covers/internal/catalog"
	"github.com/zunh-dev/album-covers/internal/credentials"
	"github.com/zunh-dev/album-covers/internal/httpclient"
)

type handlerTransport struct {
	handler http.Handler
}

func (t handlerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	t.handler.ServeHTTP(rec, req)
	return rec.Result(), nil
}

func TestTokenRequestUsesBasicAuthAndFormBody(t *testing.T) {
	t.Parallel()

	called := false
	rt := handlerTransport{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if r.Method != http.MethodPost || r.URL.Path != "/token" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Basic aWQ6c2VjcmV0" {
			t.Errorf("Authorization = %q, want Basic aWQ6c2VjcmV0", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/x-www-form-urlencoded" {
			t.Errorf("Content-Type = %q", got)
		}
		body, readErr := io.ReadAll(r.Body)
		if readErr != nil {
			t.Errorf("read request body: %v", readErr)
		}
		if string(body) != "grant_type=client_credentials" {
			t.Errorf("body = %q", string(body))
		}
		if _, writeErr := w.Write([]byte(`{"access_token":"tok","token_type":"Bearer","expires_in":3600}`)); writeErr != nil {
			t.Errorf("write mock response: %v", writeErr)
		}
	})}

	client := httpclient.New(catalog.ServiceSpotify, httpclient.DefaultRetryPolicy(), nil, httpclient.WithTransport(rt))
	creds := credentials.Credentials{ClientID: "id", ClientSecret: "secret"}
	token, err := FetchAccessToken(t.Context(), client, "https://mock.test/token", creds)
	if err != nil {
		t.Fatalf("FetchAccessToken: %v", err)
	}
	if !called || token != "tok" {
		t.Fatalf("called=%v token=%q, want true/tok", called, token)
	}
}

func TestRejectedCredentialsSayWhatToCheck(t *testing.T) {
	t.Parallel()

	rt := handlerTransport{handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		if _, writeErr := w.Write([]byte(`{"error":"invalid_client","error_description":"Invalid client"}`)); writeErr != nil {
			t.Errorf("write mock response: %v", writeErr)
		}
	})}

	client := httpclient.New(catalog.ServiceSpotify, httpclient.DefaultRetryPolicy(), nil, httpclient.WithTransport(rt))
	creds := credentials.Credentials{ClientID: "id", ClientSecret: "secret"}
	_, err := FetchAccessToken(t.Context(), client, "https://mock.test/token", creds)
	want := "Spotify did not accept the client credentials: Invalid client\n" +
		"Check SPOTIFY_CLIENT_ID and SPOTIFY_CLIENT_SECRET."
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}
