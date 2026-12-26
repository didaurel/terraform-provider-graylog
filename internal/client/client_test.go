package client

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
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

// TestGetTokenByNameAmbiguous mirrors TestGetStreamByTitleAmbiguous: Graylog
// does not enforce token name uniqueness for a user, so two tokens sharing
// a name must error rather than silently pick one.
func TestGetTokenByNameAmbiguous(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"tokens":[
			{"id":"token-1","name":"cronjob","last_access":"1970-01-01T00:00:00.000Z"},
			{"id":"token-2","name":"cronjob","last_access":"1970-01-01T00:00:00.000Z"}
		]}`))
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	token, err := c.GetTokenByName(context.Background(), "user-1", "cronjob")
	if err == nil {
		t.Fatalf("expected an error for an ambiguous name, got token: %+v", token)
	}
	if !strings.Contains(err.Error(), "2") || !strings.Contains(err.Error(), "cronjob") {
		t.Errorf("error %q should mention the match count and the name", err.Error())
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

// TestRetryRespectsRetryAfterThenSucceeds verifies a 503 is retried and
// the retried request's response is what the caller sees. Retry-After: 0
// keeps the test fast (no real backoff wait) while still exercising the
// Retry-After parsing path.
func TestRetryRespectsRetryAfterThenSucceeds(t *testing.T) {
	var attempts int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&attempts, 1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"name":"test-role","permissions":[],"read_only":false}`))
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	role, err := c.GetRole(context.Background(), "test-role")
	if err != nil {
		t.Fatalf("expected the retried request to succeed, got: %v", err)
	}
	if role == nil {
		t.Fatal("expected a role, got nil")
	}
	if got := atomic.LoadInt32(&attempts); got != 2 {
		t.Errorf("server received %d requests, want 2 (one retry)", got)
	}
}

// TestRetryGivesUpAfterMaxRetries verifies a persistently-503 endpoint is
// not retried forever: after maxRetries, the final 503 is surfaced as a
// normal apiError.
func TestRetryGivesUpAfterMaxRetries(t *testing.T) {
	var attempts int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	_, err := c.GetRole(context.Background(), "test-role")
	if err == nil {
		t.Fatal("expected an error after exhausting retries, got nil")
	}
	if !strings.Contains(err.Error(), "503") {
		t.Errorf("error %q should mention the final 503 status", err.Error())
	}
	if got := atomic.LoadInt32(&attempts); got != maxRetries+1 {
		t.Errorf("server received %d requests, want %d (initial attempt + %d retries)", got, maxRetries+1, maxRetries)
	}
}

// TestNoRetryOn500ForNonGET verifies a 500 on a non-GET method is NOT
// retried — see do()'s doc comment on why retrying it could duplicate a
// side effect that already happened server-side.
func TestNoRetryOn500ForNonGET(t *testing.T) {
	var attempts int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	resp, err := c.do(context.Background(), http.MethodPost, "/whatever", nil)
	if err != nil {
		t.Fatalf("do() returned a transport error, want the 500 response itself: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", resp.StatusCode)
	}
	if got := atomic.LoadInt32(&attempts); got != 1 {
		t.Errorf("server received %d requests, want 1 (no retry for POST on 500)", got)
	}
}

// TestRetryOn500ForGET verifies the opposite: GET has no side effects, so
// a 500 on GET IS retried.
func TestRetryOn500ForGET(t *testing.T) {
	var attempts int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&attempts, 1) == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	resp, err := c.do(context.Background(), http.MethodGet, "/whatever", nil)
	if err != nil {
		t.Fatalf("do() returned an unexpected error: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200 after retry", resp.StatusCode)
	}
	if got := atomic.LoadInt32(&attempts); got != 2 {
		t.Errorf("server received %d requests, want 2 (one retry)", got)
	}
}

// TestRedirectNotFollowed verifies CheckRedirect refuses to follow a
// redirect — the redirect target is never actually requested (so custom
// headers never reach it either), surfaced as an error rather than the
// bare 3xx response — see newHTTPClient's doc comment and
// TestRedirectReturnsClearError for that error's content.
func TestRedirectNotFollowed(t *testing.T) {
	var targetHits int32
	mux := http.NewServeMux()
	mux.HandleFunc("/source", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/target", http.StatusFound)
	})
	mux.HandleFunc("/target", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&targetHits, 1)
		w.WriteHeader(http.StatusOK)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	_, err := c.do(context.Background(), http.MethodGet, "/source", nil)
	if err == nil {
		t.Fatal("expected an error for a redirect, got nil")
	}
	if got := atomic.LoadInt32(&targetHits); got != 0 {
		t.Errorf("redirect target was requested %d times, want 0", got)
	}
}

// TestRedirectReturnsClearError verifies a refused redirect (see
// TestRedirectNotFollowed) surfaces as a specific, actionable error instead
// of falling through to apiError's unhelpful "API error 3xx: " (redirect
// responses are typically body-less) — audit n°28's finding, since 0.1.3
// and earlier would have silently followed the same redirect.
func TestRedirectReturnsClearError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://elsewhere.example.com/api", http.StatusMovedPermanently)
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	_, err := c.do(context.Background(), http.MethodGet, "/whatever", nil)
	if err == nil {
		t.Fatal("expected an error for a refused redirect, got nil")
	}
	if !strings.Contains(err.Error(), "301") || !strings.Contains(err.Error(), "https://elsewhere.example.com/api") {
		t.Errorf("error %q should mention the status code and the Location header", err.Error())
	}
}

// TestAPIErrorBodyTruncated verifies a huge error body doesn't end up
// read in full just to build a diagnostic string.
func TestAPIErrorBodyTruncated(t *testing.T) {
	big := strings.Repeat("x", maxErrorBodyBytes*2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(big))
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	_, err := c.GetRole(context.Background(), "whatever")
	if err == nil {
		t.Fatal("expected an error for a 400 response, got nil")
	}
	if len(err.Error()) > maxErrorBodyBytes+100 {
		t.Errorf("error message is %d bytes, want it capped near maxErrorBodyBytes (%d)", len(err.Error()), maxErrorBodyBytes)
	}
}

// TestListAllPagesWalksEveryPage guards against the exact regression audit
// n°32 flagged: every Get*ByTitle built on a paginated list endpoint
// (event definitions, notifications, lookup tables/caches/adapters,
// authentication backends) used to only read the first page, silently
// missing a match — or a duplicate-title ambiguity — past that page.
func TestListAllPagesWalksEveryPage(t *testing.T) {
	type item struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}

	pages := map[string]string{
		"1": `{"total":3,"page":1,"per_page":2,"count":2,"items":[{"id":"a","title":"first"},{"id":"b","title":"second"}]}`,
		"2": `{"total":3,"page":2,"per_page":2,"count":1,"items":[{"id":"c","title":"on-page-two"}]}`,
	}

	var gotPages []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		gotPages = append(gotPages, page)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(pages[page]))
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	items, err := listAllPages[item](context.Background(), c, "/whatever", "items")
	if err != nil {
		t.Fatalf("listAllPages returned an unexpected error: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 items across 2 pages, got %d: %+v", len(items), items)
	}

	var foundPageTwo bool
	for _, it := range items {
		if it.Title == "on-page-two" {
			foundPageTwo = true
		}
	}
	if !foundPageTwo {
		t.Errorf("item only present on page 2 was missed entirely — got %+v", items)
	}
	if len(gotPages) != 2 || gotPages[0] != "1" || gotPages[1] != "2" {
		t.Errorf("expected exactly 2 requests, for page=1 then page=2, got %v", gotPages)
	}
}

// TestListAllPagesMissingItemsKeyErrors guards against audit n°33's
// finding: a response missing itemsKey entirely (e.g. a typo'd key, or a
// future Graylog API rename) used to be silently treated as "0 items",
// which a Get*ByTitle caller then reports as a false "not found" instead
// of surfacing the real problem.
func TestListAllPagesMissingItemsKeyErrors(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"total":0,"page":1,"per_page":100,"count":0}`))
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	items, err := listAllPages[item](context.Background(), c, "/whatever", "items")
	if err == nil {
		t.Fatalf("expected an error for a response missing the items key, got items: %+v", items)
	}
	if !strings.Contains(err.Error(), "items") {
		t.Errorf("error %q should mention the missing key name", err.Error())
	}
}

// TestTrailingSlashEndpoint verifies an endpoint ending in "/" doesn't
// produce a double slash in request paths (".../api//roles/...").
func TestTrailingSlashEndpoint(t *testing.T) {
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"name":"test-role","permissions":[],"read_only":false}`))
	}))
	defer server.Close()

	for _, c := range []*GraylogClient{
		NewGraylogClient(server.URL+"/api//", "admin", "s3cr3t"),
		NewGraylogClientWithToken(server.URL+"/api/", "tok"),
	} {
		if _, err := c.GetRole(context.Background(), "test-role"); err != nil {
			t.Fatalf("GetRole: %v", err)
		}
		if gotPath != "/api/roles/test-role" {
			t.Errorf("request path = %q, want %q", gotPath, "/api/roles/test-role")
		}
	}
}

// TestCheckEndpoint covers the API root check run by the provider's
// Configure: only a JSON response carrying a cluster_id is accepted.
func TestCheckEndpoint(t *testing.T) {
	const graylogRoot = `{"cluster_id":"abc","version":"7.2.3"}`
	tests := []struct {
		name         string
		rootStatus   int
		contentType  string
		rootBody     string
		systemStatus int
		wantErr      string
		wantSystem   bool
	}{
		{"graylog api", http.StatusOK, "application/json", graylogRoot, http.StatusOK, "", true},
		{"authenticated but limited (403)", http.StatusOK, "application/json", graylogRoot, http.StatusForbidden, "", true},
		{"bad credentials", http.StatusOK, "application/json", graylogRoot, http.StatusUnauthorized, "rejected the configured credentials", true},
		{"web interface (missing /api)", http.StatusOK, "text/html", `<!DOCTYPE html><html></html>`, http.StatusOK, "does not look like a Graylog REST API", false},
		{"json without cluster_id", http.StatusOK, "application/json", `{"status":"ok"}`, http.StatusOK, "does not look like a Graylog REST API", false},
		{"not found", http.StatusNotFound, "text/plain", `404 page not found`, http.StatusOK, "API error 404", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var paths []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				paths = append(paths, r.URL.Path)
				if r.URL.Path == "/api/system" {
					w.WriteHeader(tt.systemStatus)
					return
				}
				w.Header().Set("Content-Type", tt.contentType)
				w.WriteHeader(tt.rootStatus)
				_, _ = w.Write([]byte(tt.rootBody))
			}))
			defer server.Close()

			root, err := NewGraylogClient(server.URL+"/api", "admin", "s3cr3t").CheckEndpoint(context.Background())
			wantPaths := []string{"/api/"}
			if tt.wantSystem {
				wantPaths = append(wantPaths, "/api/system")
			}
			if strings.Join(paths, ",") != strings.Join(wantPaths, ",") {
				t.Errorf("request paths = %v, want %v", paths, wantPaths)
			}
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if root.ClusterID != "abc" || root.Version != "7.2.3" {
					t.Errorf("root = %+v", root)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want it to contain %q", err, tt.wantErr)
			}
			if got, want := errors.Is(err, ErrInvalidCredentials), tt.systemStatus == http.StatusUnauthorized; got != want {
				t.Errorf("errors.Is(err, ErrInvalidCredentials) = %t, want %t", got, want)
			}
		})
	}
}

// TestIsRetryableStatus pins the method-aware retry policy (see do()'s doc
// comment): POST is only retried on 429, since a 503 from a proxy doesn't
// rule out the object having been created.
func TestIsRetryableStatus(t *testing.T) {
	cases := []struct {
		method string
		status int
		want   bool
	}{
		{http.MethodGet, 429, true},
		{http.MethodPost, 429, true},
		{http.MethodPut, 429, true},
		{http.MethodDelete, 429, true},
		{http.MethodGet, 503, true},
		{http.MethodPut, 503, true},
		{http.MethodDelete, 503, true},
		{http.MethodPost, 503, false},
		{http.MethodGet, 500, true},
		{http.MethodGet, 502, true},
		{http.MethodGet, 504, true},
		{http.MethodPost, 502, false},
		{http.MethodPut, 500, false},
		{http.MethodDelete, 504, false},
		{http.MethodGet, 404, false},
		{http.MethodGet, 400, false},
		{http.MethodGet, 200, false},
	}
	for _, tc := range cases {
		if got := isRetryableStatus(tc.method, tc.status); got != tc.want {
			t.Errorf("isRetryableStatus(%s, %d) = %t, want %t", tc.method, tc.status, got, tc.want)
		}
	}
}

// TestRetryOn429ForPOST verifies a rate-limited POST is retried end to end.
func TestRetryOn429ForPOST(t *testing.T) {
	var attempts int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"a":1}` {
			t.Errorf("attempt body = %q, want the original body replayed", body)
		}
		if atomic.AddInt32(&attempts, 1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	resp, err := c.do(context.Background(), http.MethodPost, "/whatever", strings.NewReader(`{"a":1}`))
	if err != nil {
		t.Fatalf("do() returned an unexpected error: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		t.Errorf("status = %d, want 201 after retry", resp.StatusCode)
	}
	if got := atomic.LoadInt32(&attempts); got != 2 {
		t.Errorf("server received %d requests, want 2 (one retry)", got)
	}
}

// TestUserAgent verifies the default User-Agent, a configured one, and that
// a custom header still overrides it.
func TestUserAgent(t *testing.T) {
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("User-Agent")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	call := func(c *GraylogClient) string {
		resp, err := c.do(context.Background(), http.MethodGet, "/", nil)
		if err != nil {
			t.Fatalf("do() returned an unexpected error: %v", err)
		}
		resp.Body.Close()
		return got
	}

	c := NewGraylogClientWithToken(server.URL, "t")
	if ua := call(c); ua != "terraform-provider-graylog" {
		t.Errorf("default User-Agent = %q, want %q", ua, "terraform-provider-graylog")
	}

	c.UserAgent = "Terraform/1.12.5 terraform-provider-graylog/0.1.8"
	if ua := call(c); ua != c.UserAgent {
		t.Errorf("User-Agent = %q, want %q", ua, c.UserAgent)
	}

	c.AddHeader("User-Agent", "custom")
	if ua := call(c); ua != "custom" {
		t.Errorf("User-Agent with custom header = %q, want %q", ua, "custom")
	}
}

// TestRetryGETAfterTimeout verifies a GET whose first attempt times out is
// retried, so one slow read doesn't fail a whole plan.
func TestRetryGETAfterTimeout(t *testing.T) {
	var attempts int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&attempts, 1) == 1 {
			time.Sleep(300 * time.Millisecond)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	c.HTTPClient.Timeout = 100 * time.Millisecond
	resp, err := c.do(context.Background(), http.MethodGet, "/whatever", nil)
	if err != nil {
		t.Fatalf("do() returned an unexpected error: %v", err)
	}
	defer resp.Body.Close()

	if got := atomic.LoadInt32(&attempts); got != 2 {
		t.Errorf("server received %d requests, want 2 (one retry)", got)
	}
}

// TestRetryGETAfterConnectionClosed verifies a GET is retried when the
// server closes the connection without answering.
func TestRetryGETAfterConnectionClosed(t *testing.T) {
	var attempts int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&attempts, 1) == 1 {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Errorf("hijack: %v", err)
				return
			}
			_ = conn.Close()
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	resp, err := c.do(context.Background(), http.MethodGet, "/whatever", nil)
	if err != nil {
		t.Fatalf("do() returned an unexpected error: %v", err)
	}
	defer resp.Body.Close()

	if got := atomic.LoadInt32(&attempts); got != 2 {
		t.Errorf("server received %d requests, want 2 (one retry)", got)
	}
}

// TestNoRetryAfterTimeoutForNonGET verifies a write that timed out isn't
// retried: the server may have applied it already.
func TestNoRetryAfterTimeoutForNonGET(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			var attempts int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				atomic.AddInt32(&attempts, 1)
				time.Sleep(300 * time.Millisecond)
				w.WriteHeader(http.StatusOK)
			}))
			defer server.Close()

			c := NewGraylogClientWithToken(server.URL, "t")
			c.HTTPClient.Timeout = 100 * time.Millisecond
			_, err := c.do(context.Background(), method, "/whatever", nil)
			if err == nil {
				t.Fatal("do() returned no error, want a timeout")
			}
			if got := atomic.LoadInt32(&attempts); got != 1 {
				t.Errorf("server received %d requests, want 1 (no retry)", got)
			}
		})
	}
}

// TestNoRetryAfterContextCanceled verifies nothing is retried once the
// caller's context is done.
func TestNoRetryAfterContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var attempts int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		cancel()
		<-r.Context().Done()
	}))
	defer server.Close()

	c := NewGraylogClientWithToken(server.URL, "t")
	_, err := c.do(ctx, http.MethodGet, "/whatever", nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("do() error = %v, want context.Canceled", err)
	}
	if got := atomic.LoadInt32(&attempts); got != 1 {
		t.Errorf("server received %d requests, want 1 (no retry)", got)
	}
}

// TestRetryGETTransportErrorExhausted verifies a GET that keeps failing
// gives up after maxRetries retries and says how many attempts were made.
func TestRetryGETTransportErrorExhausted(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close() // nothing listens there now: every attempt is refused

	c := NewGraylogClientWithToken("http://"+addr, "t")
	_, err = c.do(context.Background(), http.MethodGet, "/whatever", nil)
	if err == nil {
		t.Fatal("do() returned no error, want connection refused")
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		t.Errorf("do() error = %v, want it to wrap ECONNREFUSED", err)
	}
	if want := fmt.Sprintf("(%d attempts)", maxRetries+1); !strings.Contains(err.Error(), want) {
		t.Errorf("do() error = %q, want it to contain %q", err, want)
	}
}

type timeoutError struct{}

func (timeoutError) Error() string   { return "timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func TestIsRetryableTransportError(t *testing.T) {
	wrap := func(err error) error { return &url.Error{Op: "Get", URL: "http://x", Err: err} }
	tests := []struct {
		name   string
		method string
		err    error
		want   bool
	}{
		{"timeout GET", http.MethodGet, wrap(timeoutError{}), true},
		{"refused GET", http.MethodGet, wrap(syscall.ECONNREFUSED), true},
		{"reset GET", http.MethodGet, wrap(syscall.ECONNRESET), true},
		{"broken pipe GET", http.MethodGet, wrap(syscall.EPIPE), true},
		{"EOF GET", http.MethodGet, wrap(io.EOF), true},
		{"unexpected EOF GET", http.MethodGet, wrap(io.ErrUnexpectedEOF), true},
		{"other error GET", http.MethodGet, wrap(errors.New("x509: bad certificate")), false},
		{"timeout POST", http.MethodPost, wrap(timeoutError{}), false},
		{"timeout PUT", http.MethodPut, wrap(timeoutError{}), false},
		{"reset DELETE", http.MethodDelete, wrap(syscall.ECONNRESET), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isRetryableTransportError(tt.method, tt.err); got != tt.want {
				t.Errorf("isRetryableTransportError(%s, %v) = %v, want %v", tt.method, tt.err, got, tt.want)
			}
		})
	}
}
