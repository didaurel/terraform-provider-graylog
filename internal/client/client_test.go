package client

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestTokenAuth verifies that token authentication is sent as HTTP Basic
// Auth with the token as the username and the literal string "token" as
// the password — Graylog does NOT accept "Authorization: Bearer" for API
// tokens, confirmed against a real Graylog instance (see setAuth's doc
// comment). This test guards against that regressing silently.
func TestTokenAuth(t *testing.T) {
	var gotAuthHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthHeader = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"name":"test-role","permissions":[],"read_only":false}`))
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "my-test-token")
	if _, err := c.GetRole(context.Background(), "test-role"); err != nil {
		t.Fatalf("GetRole returned an unexpected error: %v", err)
	}

	wantCreds := base64.StdEncoding.EncodeToString([]byte("my-test-token:token"))
	wantHeader := "Basic " + wantCreds
	if gotAuthHeader != wantHeader {
		t.Errorf("Authorization header = %q, want %q (token as username, literal \"token\" as password)", gotAuthHeader, wantHeader)
	}
}

// TestBasicAuth verifies username/password Basic Auth still works as a
// distinct path from token auth.
func TestBasicAuth(t *testing.T) {
	var gotAuthHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthHeader = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"name":"test-role","permissions":[],"read_only":false}`))
	}))
	defer server.Close()

	c := NewGraylogClient(server.URL, "admin", "s3cr3t")
	if _, err := c.GetRole(context.Background(), "test-role"); err != nil {
		t.Fatalf("GetRole returned an unexpected error: %v", err)
	}

	wantCreds := base64.StdEncoding.EncodeToString([]byte("admin:s3cr3t"))
	wantHeader := "Basic " + wantCreds
	if gotAuthHeader != wantHeader {
		t.Errorf("Authorization header = %q, want %q", gotAuthHeader, wantHeader)
	}
}

// TestRequestedByHeader verifies the CSRF header Graylog requires for
// mutating requests is always sent, even on GET (harmless there, but
// simplest to apply unconditionally rather than track exceptions).
func TestRequestedByHeader(t *testing.T) {
	var gotHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("X-Requested-By")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"name":"test-role","permissions":[],"read_only":false}`))
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	if _, err := c.GetRole(context.Background(), "test-role"); err != nil {
		t.Fatalf("GetRole returned an unexpected error: %v", err)
	}

	if gotHeader != "terraform-provider-graylog" {
		t.Errorf("X-Requested-By header = %q, want %q", gotHeader, "terraform-provider-graylog")
	}
}

// TestGetRoleNotFound verifies a 404 is reported as (nil, nil) — "not
// found" is a normal outcome for Read, not an error.
func TestGetRoleNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	role, err := c.GetRole(context.Background(), "does-not-exist")
	if err != nil {
		t.Fatalf("expected no error for 404, got: %v", err)
	}
	if role != nil {
		t.Errorf("expected nil role for 404, got: %+v", role)
	}
}

// TestAPIError verifies a non-2xx, non-404 response surfaces the status
// code and body in the returned error, so Terraform diagnostics are
// actually useful to the person reading them.
func TestAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"type":"RequestError","message":"Null permissions"}`))
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	_, err := c.GetRole(context.Background(), "whatever")
	if err == nil {
		t.Fatal("expected an error for a 400 response, got nil")
	}
	if !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "Null permissions") {
		t.Errorf("error %q does not include the status code and response body", err.Error())
	}
}

// TestPathEscaping verifies names/IDs with characters that would otherwise
// break the URL (e.g. a role name containing a slash) are escaped.
func TestPathEscaping(t *testing.T) {
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// r.URL.Path is already decoded by net/http — check the escaped
		// form actually sent on the wire instead, or this test can't tell
		// an escaped "/" from a literal one.
		gotPath = r.URL.EscapedPath()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"name":"a/b","permissions":[],"read_only":false}`))
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	if _, err := c.GetRole(context.Background(), "a/b"); err != nil {
		t.Fatalf("GetRole returned an unexpected error: %v", err)
	}

	want := "/roles/a%2Fb"
	if gotPath != want {
		t.Errorf("request path = %q, want %q (name should be escaped)", gotPath, want)
	}
}
