// Package httpclient provides a small JSON-over-HTTP client implementing the
// shared policies both streaming services need:
//
//   - retries for HTTP 429 (honoring Retry-After) and 5xx server errors with
//     exponential backoff, reported to a RetryObserver;
//   - end-user error types quoting the service's own error explanation;
//   - lenient JSON decoding via encoding/json/v2 so unknown API fields never
//     break deserialization.
package httpclient

import (
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/zunh-dev/album-covers/internal/catalog"
	"github.com/zunh-dev/album-covers/internal/version"
)

const (
	requestTimeout = 30 * time.Second
	maxBodyBytes   = 10 << 20 // 10 MiB, matching typical API safety limits.
	maxDetailRunes = 300
)

// RetryPolicy configures retry persistence for transient failures.
type RetryPolicy struct {
	// MaxAttempts is the total attempts per request, including the first one.
	MaxAttempts int
	// MaxWait is the longest Retry-After worth waiting for; longer waits fail immediately.
	MaxWait time.Duration
	// Backoff is the delay before the first retry when Retry-After is absent; doubles each retry.
	Backoff time.Duration
}

// DefaultRetryPolicy returns the standard retry policy.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxAttempts: 4,
		MaxWait:     30 * time.Second,
		Backoff:     500 * time.Millisecond,
	}
}

// Wait describes a pause before retrying a request.
type Wait struct {
	Status   int
	Duration time.Duration
}

// RetryObserver receives notifications around retry pauses.
type RetryObserver interface {
	Waiting(wait Wait)
	Resumed()
}

// NopObserver discards all retry notifications.
type NopObserver struct{}

// Waiting implements RetryObserver.
func (NopObserver) Waiting(Wait) {}

// Resumed implements RetryObserver.
func (NopObserver) Resumed() {}

// RateLimitError reports an HTTP 429 that did not clear within the retry policy.
type RateLimitError struct {
	Service    catalog.Service
	Context    string
	RetryAfter *time.Duration
}

func (e *RateLimitError) Error() string {
	when := "later"
	if e.RetryAfter != nil {
		when = fmt.Sprintf("in %ds", int64(e.RetryAfter.Seconds()))
	}
	return fmt.Sprintf("%s rate limit reached while %s; try again %s", e.Service.Name(), e.Context, when)
}

// StatusError reports a non-2xx HTTP status other than 429.
type StatusError struct {
	Service    catalog.Service
	StatusCode int
	Context    string
	Detail     string
}

func (e *StatusError) Error() string {
	if e.Detail == "" {
		return fmt.Sprintf("%s answered HTTP %d while %s", e.Service.Name(), e.StatusCode, e.Context)
	}
	return fmt.Sprintf("%s answered HTTP %d while %s: %s", e.Service.Name(), e.StatusCode, e.Context, e.Detail)
}

// NetworkError reports a transport-level failure (DNS, connection, TLS, timeout).
type NetworkError struct {
	Context string
	Err     error
}

func (e *NetworkError) Error() string {
	return fmt.Sprintf("network error while %s: %v", e.Context, e.Err)
}

func (e *NetworkError) Unwrap() error {
	return e.Err
}

// UnexpectedResponseError reports a response body that does not match the API contract.
type UnexpectedResponseError struct {
	Service catalog.Service
	Context string
	Reason  string
	Err     error
}

func (e *UnexpectedResponseError) Error() string {
	return fmt.Sprintf("unexpected response from %s while %s: %s", e.Service.Name(), e.Context, e.Reason)
}

func (e *UnexpectedResponseError) Unwrap() error {
	return e.Err
}

// Response holds a completed HTTP response with its body read into memory.
type Response struct {
	StatusCode int
	Body       []byte
	RetryAfter *time.Duration
}

// IsSuccess reports whether the response has a 2xx status code.
func (r Response) IsSuccess() bool {
	return r.StatusCode >= 200 && r.StatusCode < 300
}

// Client is a service-scoped HTTP client with retry and JSON decoding helpers.
type Client struct {
	httpClient *http.Client
	service    catalog.Service
	retry      RetryPolicy
	observer   RetryObserver
	userAgent  string
}

// Option customizes a Client constructed by New.
type Option func(*Client)

// WithTransport sets the underlying HTTP transport used by Client.
func WithTransport(rt http.RoundTripper) Option {
	return func(c *Client) {
		if rt != nil {
			c.httpClient.Transport = rt
		}
	}
}

// New constructs a Client for service. If observer is nil, NopObserver is used.
func New(service catalog.Service, retry RetryPolicy, observer RetryObserver, opts ...Option) *Client {
	if observer == nil {
		observer = NopObserver{}
	}
	if retry.MaxAttempts <= 0 {
		retry.MaxAttempts = 1
	}
	c := &Client{
		httpClient: &http.Client{Timeout: requestTimeout},
		service:    service,
		retry:      retry,
		observer:   observer,
		userAgent:  "album-covers/" + version.String(),
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Service returns the service this client talks to.
func (c *Client) Service() catalog.Service {
	return c.service
}

// GetJSON performs a GET request and unmarshals the JSON response into dst.
func (c *Client) GetJSON(ctx context.Context, rawURL string, headers map[string]string, op string, dst any) error {
	resp, err := c.send(ctx, op, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
		if err != nil {
			return nil, err
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		return req, nil
	})
	if err != nil {
		return err
	}
	if !resp.IsSuccess() {
		return c.StatusError(resp, op)
	}
	return c.Decode(resp.Body, op, dst)
}

// PostForm sends a form-encoded POST and returns the raw response regardless of
// HTTP status, so callers can inspect specific failures (such as OAuth 400/401).
// Retries for 429/5xx still apply.
func (c *Client) PostForm(ctx context.Context, rawURL string, headers map[string]string, form url.Values, op string) (Response, error) {
	encoded := form.Encode()
	return c.send(ctx, op, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, strings.NewReader(encoded))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		return req, nil
	})
}

// Decode decodes JSON bytes into dst using encoding/json/v2.
func (c *Client) Decode(body []byte, op string, dst any) error {
	if err := json.Unmarshal(body, dst); err != nil {
		return &UnexpectedResponseError{
			Service: c.service,
			Context: op,
			Reason:  err.Error(),
			Err:     err,
		}
	}
	return nil
}

// StatusError turns an unsuccessful Response into a RateLimitError or StatusError.
func (c *Client) StatusError(resp Response, op string) error {
	if resp.StatusCode == http.StatusTooManyRequests {
		return &RateLimitError{
			Service:    c.service,
			Context:    op,
			RetryAfter: resp.RetryAfter,
		}
	}
	return &StatusError{
		Service:    c.service,
		StatusCode: resp.StatusCode,
		Context:    op,
		Detail:     ErrorDetail(string(resp.Body)),
	}
}

func (c *Client) send(ctx context.Context, op string, buildReq func() (*http.Request, error)) (Response, error) {
	backoff := c.retry.Backoff
	for attempt := 1; ; attempt++ {
		req, err := buildReq()
		if err != nil {
			return Response{}, &NetworkError{Context: op, Err: err}
		}
		req.Header.Set("User-Agent", c.userAgent)

		resp, err := c.doOnce(req)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return Response{}, err
			}
			return Response{}, &NetworkError{Context: op, Err: err}
		}

		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		wait := backoff
		if resp.RetryAfter != nil {
			wait = *resp.RetryAfter
		}
		worthWaiting := wait <= c.retry.MaxWait
		if resp.IsSuccess() || !retryable || !worthWaiting || attempt >= c.retry.MaxAttempts {
			return resp, nil
		}

		c.observer.Waiting(Wait{Status: resp.StatusCode, Duration: wait})
		sleepErr := sleepContext(ctx, wait)
		c.observer.Resumed()
		if sleepErr != nil {
			return Response{}, sleepErr
		}
		backoff *= 2
	}
}

func (c *Client) doOnce(req *http.Request) (Response, error) {
	rawResp, err := c.httpClient.Do(req)
	if err != nil {
		return Response{}, err
	}
	defer func() { _ = rawResp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(rawResp.Body, maxBodyBytes+1))
	if err != nil {
		return Response{}, err
	}
	if len(body) > maxBodyBytes {
		return Response{}, fmt.Errorf("response body exceeded %d bytes", maxBodyBytes)
	}

	var retryAfter *time.Duration
	if raw := strings.TrimSpace(rawResp.Header.Get("Retry-After")); raw != "" {
		if secs, parseErr := strconv.ParseUint(raw, 10, 64); parseErr == nil {
			// Guard uint64 -> int64 duration conversion against overflow.
			if secs <= uint64(time.Hour*24*365/time.Second) {
				d := time.Duration(secs) * time.Second
				retryAfter = &d
			}
		}
	}

	return Response{
		StatusCode: rawResp.StatusCode,
		Body:       body,
		RetryAfter: retryAfter,
	}, nil
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// ErrorDetail extracts a readable message from common API error response shapes:
//
//   - Spotify Web API: {"error": {"status": 404, "message": "..."}}
//   - OAuth endpoints: {"error": "invalid_client", "error_description": "..."}
//   - TIDAL JSON:API:  {"errors": [{"code": "...", "detail": "..."}]}
//
// Anything else is returned as trimmed plain text truncated to 300 runes.
func ErrorDetail(body string) string {
	if msg := extractJSONError(body); msg != "" {
		return msg
	}
	trimmed := strings.TrimSpace(body)
	runes := []rune(trimmed)
	if len(runes) > maxDetailRunes {
		return string(runes[:maxDetailRunes])
	}
	return trimmed
}

func extractJSONError(body string) string {
	var doc struct {
		Error            jsontext.Value `json:"error"`
		ErrorDescription string         `json:"error_description"`
		Errors           []struct {
			Code   string `json:"code"`
			Detail string `json:"detail"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		return ""
	}
	if len(doc.Error) > 0 {
		var nested struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(doc.Error, &nested); err == nil && nested.Message != "" {
			return nested.Message
		}
		if doc.ErrorDescription != "" {
			return doc.ErrorDescription
		}
		var errStr string
		if err := json.Unmarshal(doc.Error, &errStr); err == nil && errStr != "" {
			return errStr
		}
	}
	if len(doc.Errors) > 0 {
		if doc.Errors[0].Detail != "" {
			return doc.Errors[0].Detail
		}
		if doc.Errors[0].Code != "" {
			return doc.Errors[0].Code
		}
	}
	return ""
}
