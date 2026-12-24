// system.go - API root check, used by the provider's Configure to make sure
// the endpoint really is a Graylog REST API before any resource is read.
package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// ErrInvalidCredentials is wrapped by CheckEndpoint's error when Graylog
// rejects the credentials, so callers can tell it from a bad endpoint.
var ErrInvalidCredentials = errors.New("invalid credentials")

// APIRoot is the subset of the API root response (GET <endpoint>/) the
// provider relies on.
type APIRoot struct {
	ClusterID string `json:"cluster_id"`
	Version   string `json:"version"`
}

// CheckEndpoint verifies that BaseURL points at a Graylog REST API.
//
// Every resource's Read treats a 404 as "deleted outside Terraform" and
// drops the resource from state. If the endpoint were wrong (e.g. a
// reverse proxy answering 404 for an unknown path), a refresh would
// silently empty the state and the next plan would propose recreating
// everything. A missing "/api" suffix is just as wrong but fails
// differently: the web interface answers 200 with HTML. Checking the API
// root's JSON (which carries cluster_id) once up front catches both.
//
// The API root doesn't require authentication (it answers 200 even with
// wrong credentials, checked on 7.2.3), so the credentials are checked
// separately with GET /system: 401 without valid credentials, 200 for any
// authenticated user, a Reader included. Only a 401 fails; any other
// status is left for the real calls to report.
func (c *GraylogClient) CheckEndpoint(ctx context.Context) (*APIRoot, error) {
	resp, err := c.do(ctx, http.MethodGet, "/", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s does not look like a Graylog REST API: %w (the endpoint must point at the API, usually ending in /api)", c.BaseURL, apiError(resp))
	}

	var root APIRoot
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxErrorBodyBytes)).Decode(&root); err != nil || root.ClusterID == "" {
		return nil, fmt.Errorf("%s does not look like a Graylog REST API: the response is not the expected JSON with a cluster_id (the endpoint must point at the API, usually ending in /api)", c.BaseURL)
	}

	if err := c.checkCredentials(ctx); err != nil {
		return nil, err
	}
	return &root, nil
}

// checkCredentials fails only if GET /system answers 401 (see CheckEndpoint).
func (c *GraylogClient) checkCredentials(ctx context.Context) error {
	resp, err := c.do(ctx, http.MethodGet, "/system", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBodyBytes))

	if resp.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("%w: the Graylog API at %s rejected the configured credentials (HTTP 401 on /system), check the username/password or token", ErrInvalidCredentials, c.BaseURL)
	}
	return nil
}
