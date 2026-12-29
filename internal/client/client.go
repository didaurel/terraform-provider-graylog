// client.go - HTTP client core for the Graylog API
//
// This file holds the client struct, constructors, authentication, and a
// generic request helper shared by every resource type. Per-object-type
// CRUD logic (roles, users, ...) lives in its own file (roles.go, users.go)
// so this stays a stable, small surface as more object types are added.
package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// AuthType constants for the authentication type
const (
	AuthTypeBasic = "basic"
	AuthTypeToken = "token"
)

// defaultTimeout bounds every HTTP request — without it, a stuck connection
// or a Graylog instance that stops responding mid-request would hang the
// provider (and therefore `tofu plan`/`apply`) indefinitely.
const defaultTimeout = 30 * time.Second

// maxErrorBodyBytes caps how much of a non-2xx response body apiError will
// read into an error message. An error response is normally a short JSON
// object; without a cap, a misbehaving endpoint (or something other than
// Graylog answering on that URL) could return an unbounded body that gets
// read fully into memory just to build a diagnostic string.
const maxErrorBodyBytes = 64 * 1024

// Retry tuning for do(): bounded exponential backoff with full jitter,
// capped, on a 429/5xx response or a GET's transport error.
const (
	maxRetries         = 3
	maxRetryAfterDelay = 30 * time.Second
)

// Backoff delays. Variables only so tests can shorten them (see
// TestMain); nothing else changes them.
var (
	retryBaseDelay = 500 * time.Millisecond
	maxRetryDelay  = 5 * time.Second
)

const defaultUserAgent = "terraform-provider-graylog"

// GraylogClient is the client used to communicate with the Graylog API
type GraylogClient struct {
	// BaseURL is the API base URL (e.g. https://graylog.example.com/api)
	BaseURL string
	// AuthType is the authentication type (basic or token)
	AuthType string
	// Credentials for Basic authentication
	Username string
	Password string
	// Token for token authentication
	Token string
	// Headers are custom headers added to every request
	Headers map[string]string
	// UserAgent is sent on every request; defaultUserAgent if empty. A
	// custom "User-Agent" in Headers takes precedence.
	UserAgent string
	// HTTPClient is the reusable HTTP client
	HTTPClient *http.Client
	// inputTypeCache memoizes GetInputType by input type name: it's called
	// on every graylog_input Read/ModifyPlan, but a type's field metadata
	// (which keys are is_encrypted) is static for the lifetime of a
	// Graylog version — no reason to hit the API again for the same type.
	// A sync.Map's zero value is ready to use, so no constructor change
	// is needed. A nil cached value (type not found) is cached too, to
	// avoid repeating a 404 on every call just as much as a hit.
	inputTypeCache sync.Map
}

// newHTTPClient builds the http.Client shared by both constructors.
//
// CheckRedirect refuses to follow any redirect: Graylog's REST API has no
// legitimate reason to issue one (confirmed empirically — every endpoint
// this provider calls responds directly), and blindly following one would
// carry this client's custom `headers` (e.g. an auth-proxy bypass token,
// see the provider's `headers` attribute) to whatever host the Location
// points at. Go's own http.Client already strips Authorization/Cookie on a
// cross-host redirect, but it has no way to know our custom headers carry
// equivalent sensitivity — refusing the redirect outright avoids relying
// on a same-host assumption that a misconfigured or compromised endpoint
// could violate. The caller's own status check turns the resulting 3xx
// response into a clear apiError instead of it being followed silently.
func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout: defaultTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// normalizeBaseURL strips trailing slashes: every request path starts with
// "/", so ".../api/" would otherwise produce ".../api//roles".
func normalizeBaseURL(baseURL string) string {
	return strings.TrimRight(baseURL, "/")
}

// NewGraylogClient creates a new Graylog client using Basic authentication
func NewGraylogClient(baseURL, username, password string) *GraylogClient {
	return &GraylogClient{
		BaseURL:    normalizeBaseURL(baseURL),
		AuthType:   AuthTypeBasic,
		Username:   username,
		Password:   password,
		Headers:    make(map[string]string),
		HTTPClient: newHTTPClient(),
	}
}

// NewGraylogClientWithToken creates a new Graylog client using token authentication
func NewGraylogClientWithToken(baseURL, token string) *GraylogClient {
	return &GraylogClient{
		BaseURL:    normalizeBaseURL(baseURL),
		AuthType:   AuthTypeToken,
		Token:      token,
		Headers:    make(map[string]string),
		HTTPClient: newHTTPClient(),
	}
}

// AddHeader adds a custom header that will be sent with every request
func (c *GraylogClient) AddHeader(key, value string) {
	if c.Headers == nil {
		c.Headers = make(map[string]string)
	}
	c.Headers[key] = value
}

// setAuth sets up authentication on the request
func (c *GraylogClient) setAuth(req *http.Request) {
	switch c.AuthType {
	case AuthTypeToken:
		// Graylog does not accept "Authorization: Bearer" for API tokens —
		// it requires Basic Auth with the token as the username and the
		// literal string "token" as the password (confirmed in the official
		// docs: https://go2docs.graylog.org/current/setting_up_graylog/rest_api_access_tokens.htm).
		req.SetBasicAuth(c.Token, "token")
	default:
		req.SetBasicAuth(c.Username, c.Password)
	}
}

// setHeaders adds the custom headers to the request
func (c *GraylogClient) setHeaders(req *http.Request) {
	// CSRF header required by Graylog for POST/PUT/DELETE requests
	req.Header.Set("X-Requested-By", "terraform-provider-graylog")

	userAgent := c.UserAgent
	if userAgent == "" {
		userAgent = defaultUserAgent
	}
	req.Header.Set("User-Agent", userAgent)

	for key, value := range c.Headers {
		req.Header.Set(key, value)
	}
}

// do builds and sends a request against path (relative to BaseURL),
// applying authentication and the common headers every call needs. It does
// not decode the response or inspect the status code for success/not-found
// purposes — each object-type file does that itself, since what counts as
// success/not-found differs per endpoint (e.g. GET treats 404 as "not
// found", DELETE accepts 204).
//
// It does retry a 429 or 5xx response with bounded exponential backoff
// (full jitter, capped at maxRetryDelay, honoring a Retry-After header when
// present up to maxRetryAfterDelay). The retry policy is method-aware,
// because retrying a request that already took effect server-side must not
// duplicate that effect:
//   - 429 (Too Many Requests) is retried for every method: it means the
//     request was rejected before being processed.
//   - 503 is retried for every method except POST. A reverse proxy can
//     answer 503 after forwarding the request, so a retried POST could
//     create the same object twice; PUT and DELETE are idempotent.
//   - 500/502/504 are only retried for GET.
//
// A GET is also retried after a transport error that a later attempt can
// fix (see isRetryableTransportError): a timeout, a refused or reset
// connection, or a connection closed mid-response. Reported on a real
// instance answering some reads in 5-11s under parallel load (December
// 2026): one timed-out read failed a whole plan. Other methods aren't: the
// request may have been applied before the connection failed. Nothing is
// retried once ctx is done.
//
// Every attempt is logged at DEBUG (method, path, status, duration — never
// bodies or headers, which carry credentials and secret configuration), and
// every retry at WARN. Visible with TF_LOG=DEBUG.
func (c *GraylogClient) do(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = io.ReadAll(body)
		if err != nil {
			return nil, fmt.Errorf("error reading request body: %w", err)
		}
	}

	for attempt := 0; ; attempt++ {
		var reqBody io.Reader
		if bodyBytes != nil {
			reqBody = bytes.NewReader(bodyBytes)
		}

		req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reqBody)
		if err != nil {
			return nil, fmt.Errorf("error creating request: %w", err)
		}

		c.setAuth(req)
		if bodyBytes != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Accept", "application/json")
		c.setHeaders(req)

		logFields := map[string]interface{}{
			"method":  method,
			"path":    path,
			"attempt": attempt + 1,
		}
		start := time.Now()
		resp, err := c.HTTPClient.Do(req)
		logFields["duration_ms"] = time.Since(start).Milliseconds()
		if err != nil {
			logFields["error"] = err.Error()
			if ctx.Err() == nil && attempt < maxRetries && isRetryableTransportError(method, err) {
				delay := retryDelay(nil, attempt)
				logFields["retry_in_ms"] = delay.Milliseconds()
				tflog.Warn(ctx, "Graylog API request failed, will be retried", logFields)
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(delay):
				}
				continue
			}
			tflog.Debug(ctx, "Graylog API request failed", logFields)
			if attempt > 0 {
				return nil, fmt.Errorf("error calling API (%d attempts): %w", attempt+1, err)
			}
			return nil, fmt.Errorf("error calling API: %w", err)
		}
		logFields["status"] = resp.StatusCode
		tflog.Debug(ctx, "Graylog API request", logFields)

		// A redirect isn't followed (see newHTTPClient's doc comment), so
		// http.Client hands back the 3xx response itself rather than an
		// error — without this, every caller's own status check falls
		// through to apiError and reports an unhelpful "API error 3xx: "
		// (redirect responses are typically body-less). Surfacing it here
		// instead, with the Location header, tells anyone whose endpoint
		// used to be silently redirected (e.g. http:// to https://,
		// working in 0.1.3 and earlier) exactly what changed and what to
		// do about it. 304 Not Modified isn't a redirect: Graylog's
		// sidecar endpoints answer it to a DELETE that had nothing to
		// delete, and the caller's status check decides.
		if resp.StatusCode >= 300 && resp.StatusCode < 400 && resp.StatusCode != http.StatusNotModified {
			location := resp.Header.Get("Location")
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			return nil, fmt.Errorf("API endpoint redirected (%d) to %q — set endpoint to that URL directly (redirects are not followed)", resp.StatusCode, location)
		}

		if attempt >= maxRetries || !isRetryableStatus(method, resp.StatusCode) {
			return resp, nil
		}

		delay := retryDelay(resp, attempt)
		logFields["retry_in_ms"] = delay.Milliseconds()
		tflog.Warn(ctx, "Graylog API request will be retried", logFields)
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
	}
}

// isRetryableStatus reports whether a response is worth retrying — see
// do()'s doc comment for the method-aware reasoning.
func isRetryableStatus(method string, status int) bool {
	switch status {
	case http.StatusTooManyRequests:
		return true
	case http.StatusServiceUnavailable:
		return method != http.MethodPost
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusGatewayTimeout:
		return method == http.MethodGet
	default:
		return false
	}
}

// isRetryableTransportError reports whether err, returned by the HTTP
// client for a request with this method, is worth retrying: only for GET
// (see do()), and only for errors a later attempt can fix. A positive list,
// so that e.g. a certificate or URL error fails right away.
func isRetryableTransportError(method string, err error) bool {
	if method != http.MethodGet {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	return errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, io.EOF)
}

// retryDelay picks how long to wait before the next attempt: the
// response's Retry-After header if present and sane (resp is nil after a
// transport error), otherwise a capped
// exponential backoff with full jitter (spreads out retries from
// concurrent operations instead of waking them all up at once).
func retryDelay(resp *http.Response, attempt int) time.Duration {
	if resp != nil {
		if d, ok := parseRetryAfter(resp.Header.Get("Retry-After")); ok {
			return d
		}
	}

	delay := retryBaseDelay * time.Duration(1<<attempt)
	if delay > maxRetryDelay {
		delay = maxRetryDelay
	}
	return time.Duration(rand.Int63n(int64(delay)))
}

// parseRetryAfter parses a Retry-After header value, either delay-seconds
// or an HTTP-date, capped at maxRetryAfterDelay so a misbehaving or
// malicious endpoint can't stall an apply for an arbitrary amount of time.
func parseRetryAfter(value string) (time.Duration, bool) {
	if value == "" {
		return 0, false
	}

	var delay time.Duration
	if seconds, err := strconv.Atoi(value); err == nil {
		if seconds < 0 {
			return 0, false
		}
		delay = time.Duration(seconds) * time.Second
	} else if t, err := http.ParseTime(value); err == nil {
		delay = time.Until(t)
		if delay < 0 {
			return 0, false
		}
	} else {
		return 0, false
	}

	if delay > maxRetryAfterDelay {
		delay = maxRetryAfterDelay
	}
	return delay, true
}

// apiError builds an error from a non-2xx response body, for callers that
// need a uniform error message across object types. The body is capped at
// maxErrorBodyBytes — see its doc comment.
func apiError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
	return fmt.Errorf("API error %d: %s", resp.StatusCode, string(body))
}
