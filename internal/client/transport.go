// transport.go - TLS and timeout options for the HTTP client.
package client

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// TransportOptions configures the HTTP transport. The zero value keeps the
// defaults: system CA pool, certificate verification on, defaultTimeout.
type TransportOptions struct {
	// CACertificatePEM is one or more PEM certificates trusted in addition
	// to the system pool (e.g. an internal CA).
	CACertificatePEM string
	// InsecureSkipVerify disables server certificate verification.
	InsecureSkipVerify bool
	// Timeout bounds each HTTP request; defaultTimeout if zero.
	Timeout time.Duration
}

// ConfigureTransport applies opts to the client's HTTP client.
func (c *GraylogClient) ConfigureTransport(opts TransportOptions) error {
	if opts.Timeout < 0 {
		return errors.New("timeout must not be negative")
	}

	tlsConfig := &tls.Config{
		MinVersion: tls.VersionTLS12,
		// Only set when explicitly asked for; the provider warns about it.
		InsecureSkipVerify: opts.InsecureSkipVerify, //nolint:gosec
	}

	if opts.CACertificatePEM != "" {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM([]byte(opts.CACertificatePEM)) {
			return errors.New("ca_certificate contains no valid PEM certificate")
		}
		tlsConfig.RootCAs = pool
	}

	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return fmt.Errorf("unexpected default transport type %T", http.DefaultTransport)
	}
	transport := base.Clone()
	transport.TLSClientConfig = tlsConfig

	if c.HTTPClient == nil {
		c.HTTPClient = newHTTPClient()
	}
	c.HTTPClient.Transport = transport
	c.HTTPClient.Timeout = defaultTimeout
	if opts.Timeout > 0 {
		c.HTTPClient.Timeout = opts.Timeout
	}
	return nil
}
