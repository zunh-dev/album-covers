package httpclient

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"

	"github.com/zunh-dev/album-covers/internal/catalog"
)

var noWaitPolicy = RetryPolicy{
	MaxAttempts: 3,
	MaxWait:     time.Second,
	Backoff:     0,
}

type handlerTransport struct {
	handler http.Handler
}

func (t handlerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	t.handler.ServeHTTP(rec, req)
	return rec.Result(), nil
}

type errorTransport struct {
	err error
}

func (t errorTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, t.err
}

type eventRecorder struct {
	events []string
}

func (r *eventRecorder) Waiting(w Wait) {
	r.events = append(r.events, fmt.Sprintf("wait %d %v", w.Status, w.Duration))
}

func (r *eventRecorder) Resumed() {
	r.events = append(r.events, "resume")
}

func writeBody(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	if _, err := w.Write([]byte(body)); err != nil {
		t.Errorf("write mock response: %v", err)
	}
}

func TestRetriesRateLimitsAndServerErrors(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	rt := handlerTransport{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			if got := r.Header.Get("Accept"); got != "application/json" {
				t.Errorf("Accept header = %q, want application/json", got)
			}
			writeBody(t, w, `{"n":1}`)
		}
	})}

	rec := &eventRecorder{}
	client := New(catalog.ServiceTidal, noWaitPolicy, rec, WithTransport(rt))

	var ans struct {
		N int `json:"n"`
	}
	err := client.GetJSON(t.Context(), "https://mock.test/x", map[string]string{"Accept": "application/json"}, "testing", &ans)
	if err != nil {
		t.Fatalf("GetJSON: %v", err)
	}
	if ans.N != 1 {
		t.Fatalf("got N=%d, want 1", ans.N)
	}
	wantEvents := []string{"wait 429 0s", "resume", "wait 503 0s", "resume"}
	if diff := cmp.Diff(wantEvents, rec.events); diff != "" {
		t.Fatalf("events mismatch (-want +got):\n%s", diff)
	}
}

func TestGivesUpAfterMaxAttemptsWithServiceExplanation(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	rt := handlerTransport{handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
		writeBody(t, w, `{"error":{"status":500,"message":"Server error"}}`)
	})}

	client := New(catalog.ServiceSpotify, noWaitPolicy, nil, WithTransport(rt))
	var dst map[string]any
	err := client.GetJSON(t.Context(), "https://mock.test/x", nil, "fetching x", &dst)
	want := "Spotify answered HTTP 500 while fetching x: Server error"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
	if calls.Load() != 3 {
		t.Fatalf("calls = %d, want 3", calls.Load())
	}
}

func TestFailsFastWhenRetryAfterTooLong(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	rt := handlerTransport{handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusTooManyRequests)
	})}

	client := New(catalog.ServiceTidal, noWaitPolicy, nil, WithTransport(rt))
	var dst map[string]any
	err := client.GetJSON(t.Context(), "https://mock.test/x", nil, "fetching x", &dst)
	want := "TIDAL rate limit reached while fetching x; try again in 3600s"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
}

func TestDoesNotRetryClientErrors(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	rt := handlerTransport{handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		writeBody(t, w, `{"errors":[{"code":"UNAUTHORIZED","detail":"Invalid token"}]}`)
	})}

	client := New(catalog.ServiceTidal, noWaitPolicy, nil, WithTransport(rt))
	var dst map[string]any
	err := client.GetJSON(t.Context(), "https://mock.test/x", nil, "fetching x", &dst)
	want := "TIDAL answered HTTP 401 while fetching x: Invalid token"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
}

func TestReportsUnexpectedJSON(t *testing.T) {
	t.Parallel()

	rt := handlerTransport{handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeBody(t, w, `{"n":"one"}`)
	})}

	client := New(catalog.ServiceTidal, noWaitPolicy, nil, WithTransport(rt))
	var dst struct {
		N int `json:"n"`
	}
	err := client.GetJSON(t.Context(), "https://mock.test/x", nil, "reading n", &dst)
	if err == nil || !strings.HasPrefix(err.Error(), "unexpected response from TIDAL while reading n: ") {
		t.Fatalf("err = %v", err)
	}
}

func TestReportsNetworkFailures(t *testing.T) {
	t.Parallel()

	client := New(
		catalog.ServiceTidal,
		noWaitPolicy,
		nil,
		WithTransport(errorTransport{err: errors.New("connection refused")}),
	)
	var dst map[string]any
	err := client.GetJSON(t.Context(), "https://mock.test/x", nil, "fetching x", &dst)
	if err == nil || !strings.HasPrefix(err.Error(), "network error while fetching x: ") {
		t.Fatalf("err = %v", err)
	}
}

func TestErrorDetailShapes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		body string
		want string
	}{
		{`{"error":{"status":400,"message":"Invalid id"}}`, "Invalid id"},
		{`{"error":"invalid_client","error_description":"Invalid client"}`, "Invalid client"},
		{`{"error":"invalid_client"}`, "invalid_client"},
		{`{"errors":[{"code":"X","detail":"Bad token"}]}`, "Bad token"},
		{`{"errors":[{"code":"NOT_FOUND"}]}`, "NOT_FOUND"},
		{"  Forbidden\n", "Forbidden"},
		{"", ""},
	}
	for _, tc := range tests {
		if got := ErrorDetail(tc.body); got != tc.want {
			t.Errorf("ErrorDetail(%q) = %q, want %q", tc.body, got, tc.want)
		}
	}

	long := strings.Repeat("é", 400)
	if got := utf8.RuneCountInString(ErrorDetail(long)); got != 300 {
		t.Fatalf("long ErrorDetail rune count = %d, want 300", got)
	}
}
