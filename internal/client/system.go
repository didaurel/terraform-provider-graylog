// system.go - API root check, used by the provider's Configure to make sure
// the endpoint really is a Graylog REST API before any resource is read.
package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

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
func (c *GraylogClient) CheckEndpoint(ctx context.Context) (*APIRoot, error) {
	resp, err := c.do(ctx, http.MethodGet, "/", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, fmt.Errorf("the Graylog API at %s rejected the configured credentials (HTTP %d)", c.BaseURL, resp.StatusCode)
	default:
		return nil, fmt.Errorf("%s does not look like a Graylog REST API: %w (the endpoint must point at the API, usually ending in /api)", c.BaseURL, apiError(resp))
	}

	var root APIRoot
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxErrorBodyBytes)).Decode(&root); err != nil || root.ClusterID == "" {
		return nil, fmt.Errorf("%s does not look like a Graylog REST API: the response is not the expected JSON with a cluster_id (the endpoint must point at the API, usually ending in /api)", c.BaseURL)
	}
	return &root, nil
}
