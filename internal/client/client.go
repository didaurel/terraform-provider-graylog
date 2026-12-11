// client.go - HTTP client core for the Graylog API
//
// This file holds the client struct, constructors, authentication, and a
// generic request helper shared by every resource type. Per-object-type
// CRUD logic (roles, users, ...) lives in its own file (roles.go, users.go)
// so this stays a stable, small surface as more object types are added.
package client

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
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

// NewGraylogClient creates a new Graylog client using Basic authentication
func NewGraylogClient(baseURL, username, password string) *GraylogClient {
	return &GraylogClient{
		BaseURL:    baseURL,
		AuthType:   AuthTypeBasic,
		Username:   username,
		Password:   password,
		Headers:    make(map[string]string),
		HTTPClient: &http.Client{Timeout: defaultTimeout},
	}
}

// NewGraylogClientWithToken creates a new Graylog client using token authentication
func NewGraylogClientWithToken(baseURL, token string) *GraylogClient {
	return &GraylogClient{
		BaseURL:    baseURL,
		AuthType:   AuthTypeToken,
		Token:      token,
		Headers:    make(map[string]string),
		HTTPClient: &http.Client{Timeout: defaultTimeout},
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

	for key, value := range c.Headers {
		req.Header.Set(key, value)
	}
}

// do builds and sends a request against path (relative to BaseURL),
// applying authentication and the common headers every call needs. It does
// not decode the response or inspect the status code — each object-type
// file does that itself, since what counts as success/not-found differs
// per endpoint (e.g. GET treats 404 as "not found", DELETE accepts 204).
func (c *GraylogClient) do(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return nil, fmt.Errorf("error creating request: %w", err)
	}

	c.setAuth(req)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	c.setHeaders(req)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("error calling API: %w", err)
	}
	return resp, nil
}

// apiError builds an error from a non-2xx response body, for callers that
// need a uniform error message across object types.
func apiError(resp *http.Response) error {
	body, _ := io.ReadAll(resp.Body)
	return fmt.Errorf("API error %d: %s", resp.StatusCode, string(body))
}
