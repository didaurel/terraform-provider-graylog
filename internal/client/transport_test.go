package client

import (
	"context"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTLSTestServer(t *testing.T, handler http.HandlerFunc) (*httptest.Server, string) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	caPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
	return server, caPEM
}

func okHandler(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }

func getStatus(c *GraylogClient) (int, error) {
	resp, err := c.do(context.Background(), http.MethodGet, "/", nil)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}

// TestTLSUnknownCAFails verifies the default transport rejects a server
// signed by an untrusted CA.
func TestTLSUnknownCAFails(t *testing.T) {
	server, _ := newTLSTestServer(t, okHandler)

	c := NewGraylogClientWithToken(server.URL, "t")
	if err := c.ConfigureTransport(TransportOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := getStatus(c); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("err = %v, want a certificate verification error", err)
	}
}

// TestTLSCustomCA verifies ca_certificate makes the server trusted.
func TestTLSCustomCA(t *testing.T) {
	server, caPEM := newTLSTestServer(t, okHandler)

	c := NewGraylogClientWithToken(server.URL, "t")
	if err := c.ConfigureTransport(TransportOptions{CACertificatePEM: caPEM}); err != nil {
		t.Fatal(err)
	}
	if status, err := getStatus(c); err != nil || status != http.StatusOK {
		t.Fatalf("status = %d, err = %v, want 200", status, err)
	}
}

// TestTLSInsecureSkipVerify verifies verification can be turned off.
func TestTLSInsecureSkipVerify(t *testing.T) {
	server, _ := newTLSTestServer(t, okHandler)

	c := NewGraylogClientWithToken(server.URL, "t")
	if err := c.ConfigureTransport(TransportOptions{InsecureSkipVerify: true}); err != nil {
		t.Fatal(err)
	}
	if status, err := getStatus(c); err != nil || status != http.StatusOK {
		t.Fatalf("status = %d, err = %v, want 200", status, err)
	}
}

// TestTLSInvalidCA verifies a non-PEM ca_certificate is rejected up front.
func TestTLSInvalidCA(t *testing.T) {
	c := NewGraylogClientWithToken("https://graylog.invalid/api", "t")
	err := c.ConfigureTransport(TransportOptions{CACertificatePEM: "not a pem"})
	if err == nil || !strings.Contains(err.Error(), "PEM") {
		t.Fatalf("err = %v, want a PEM error", err)
	}
}

// TestTransportKeepsRedirectPolicy verifies ConfigureTransport doesn't
// replace the http.Client (and its no-redirect CheckRedirect).
func TestTransportKeepsRedirectPolicy(t *testing.T) {
	c := NewGraylogClientWithToken("https://graylog.invalid/api", "t")
	before := c.HTTPClient
	if err := c.ConfigureTransport(TransportOptions{}); err != nil {
		t.Fatal(err)
	}
	if c.HTTPClient != before || c.HTTPClient.CheckRedirect == nil {
		t.Fatal("ConfigureTransport replaced the http.Client or dropped CheckRedirect")
	}
	if c.HTTPClient.Timeout != defaultTimeout {
		t.Errorf("Timeout = %s, want default %s", c.HTTPClient.Timeout, defaultTimeout)
	}
}

// TestTimeout verifies a configured timeout aborts a slow request.
func TestTimeout(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	defer close(release)

	c := NewGraylogClientWithToken(server.URL, "t")
	if err := c.ConfigureTransport(TransportOptions{Timeout: 200 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := getStatus(c)
	if err == nil {
		t.Fatal("want a timeout error")
	}
	var timeoutErr interface{ Timeout() bool }
	if !errors.As(err, &timeoutErr) || !timeoutErr.Timeout() {
		t.Errorf("err = %v, want a timeout error", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("request took %s, timeout not applied", elapsed)
	}
}

// TestNegativeTimeout verifies a negative timeout is rejected.
func TestNegativeTimeout(t *testing.T) {
	c := NewGraylogClientWithToken("https://graylog.invalid/api", "t")
	if err := c.ConfigureTransport(TransportOptions{Timeout: -time.Second}); err == nil {
		t.Fatal("want an error for a negative timeout")
	}
}
