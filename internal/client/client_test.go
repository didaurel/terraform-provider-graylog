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

// TestGetStreamByTitleAmbiguous verifies that two streams sharing a title
// (Graylog does not enforce stream titles to be unique) produces an error
// instead of silently returning the first match — a wrong, unannounced ID
// would risk wiring a data source consumer to the wrong stream entirely.
func TestGetStreamByTitleAmbiguous(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"streams":[
			{"id":"stream-1","title":"Firewall","index_set_id":"idx-1"},
			{"id":"stream-2","title":"Firewall","index_set_id":"idx-1"}
		],"total":2}`))
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	stream, err := c.GetStreamByTitle(context.Background(), "Firewall")
	if err == nil {
		t.Fatalf("expected an error for an ambiguous title, got stream: %+v", stream)
	}
	if !strings.Contains(err.Error(), "2") || !strings.Contains(err.Error(), "Firewall") {
		t.Errorf("error %q should mention the match count and the title", err.Error())
	}
}

// TestGetInputTypeEncryptedFieldNames verifies EncryptedFieldNames only
// picks up fields with is_encrypted: true from a real-shaped response
// (modeled on GELF TCP's actual /system/inputs/types/{type} output).
func TestGetInputTypeEncryptedFieldNames(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{
			"type": "org.graylog2.inputs.gelf.tcp.GELFTCPInput",
			"requested_configuration": {
				"bind_address": {"is_encrypted": false},
				"tls_key_password": {"is_encrypted": true}
			}
		}`))
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	def, err := c.GetInputType(context.Background(), "org.graylog2.inputs.gelf.tcp.GELFTCPInput")
	if err != nil {
		t.Fatalf("GetInputType returned an unexpected error: %v", err)
	}

	names := def.EncryptedFieldNames()
	if !names["tls_key_password"] {
		t.Errorf("expected tls_key_password to be reported as encrypted, got: %+v", names)
	}
	if names["bind_address"] {
		t.Errorf("expected bind_address to NOT be reported as encrypted, got: %+v", names)
	}
}

// TestGetInputTypeNotFound verifies a 404 is reported as (nil, nil) —
// callers treat a missing/unknown input type as "no known encrypted
// fields" rather than an error.
func TestGetInputTypeNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	def, err := c.GetInputType(context.Background(), "does.not.Exist")
	if err != nil {
		t.Fatalf("expected no error for 404, got: %v", err)
	}
	if def != nil {
		t.Errorf("expected nil definition for 404, got: %+v", def)
	}
}

// TestGetIndexSetByTitleAmbiguous mirrors TestGetStreamByTitleAmbiguous
// for index sets, which have the same non-unique-title property.
func TestGetIndexSetByTitleAmbiguous(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"index_sets":[
			{"id":"idx-1","title":"Default","index_prefix":"a"},
			{"id":"idx-2","title":"Default","index_prefix":"b"}
		],"total":2}`))
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	indexSet, err := c.GetIndexSetByTitle(context.Background(), "Default")
	if err == nil {
		t.Fatalf("expected an error for an ambiguous title, got index set: %+v", indexSet)
	}
	if !strings.Contains(err.Error(), "2") || !strings.Contains(err.Error(), "Default") {
		t.Errorf("error %q should mention the match count and the title", err.Error())
	}
}
