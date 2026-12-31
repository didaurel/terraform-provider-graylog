// sidecars.go - Graylog sidecars and their configuration assignments
//
// A sidecar registers itself (SidecarResource, 7.x), identified by its
// node_id; it can't be created or deleted through the API. Its
// assignments come from configurations whose tags match the sidecar's
// (recomputed by Graylog at each check-in, assigned_from_tags non-empty)
// or are set manually. PUT /sidecars/configurations replaces a sidecar's
// manual assignments and keeps the tag-based ones.
package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// SidecarAssignment is a configuration assigned to a sidecar
// (ConfigurationAssignment, 7.x).
type SidecarAssignment struct {
	CollectorID      string   `json:"collector_id"`
	ConfigurationID  string   `json:"configuration_id"`
	AssignedFromTags []string `json:"assigned_from_tags"`
}

// Manual reports whether the assignment was set manually, not from tags.
func (a SidecarAssignment) Manual() bool {
	return len(a.AssignedFromTags) == 0
}

// SidecarNodeDetails is what a sidecar reports about its host.
type SidecarNodeDetails struct {
	OperatingSystem string   `json:"operating_system"`
	IP              string   `json:"ip"`
	Tags            []string `json:"tags"`
}

// Sidecar is a registered sidecar (SidecarSummary, 7.x).
type Sidecar struct {
	NodeID         string              `json:"node_id"`
	NodeName       string              `json:"node_name"`
	NodeDetails    SidecarNodeDetails  `json:"node_details"`
	Assignments    []SidecarAssignment `json:"assignments"`
	LastSeen       any                 `json:"last_seen"`
	SidecarVersion string              `json:"sidecar_version"`
	Active         bool                `json:"active"`
}

// GetSidecar retrieves a sidecar by node ID; nil if none has registered
// with it.
// Endpoint: GET /sidecars/{node_id}
func (c *GraylogClient) GetSidecar(ctx context.Context, nodeID string) (*Sidecar, error) {
	return doJSON[Sidecar](ctx, c, http.MethodGet, "/sidecars/"+url.PathEscape(nodeID), nil, notFoundIsNil())
}

// GetSidecarByName finds a sidecar by node name: nil (no error) if none
// has it, an error if several do.
// Endpoint: GET /sidecars/all
func (c *GraylogClient) GetSidecarByName(ctx context.Context, name string) (*Sidecar, error) {
	list, err := doJSON[struct {
		Sidecars []Sidecar `json:"sidecars"`
	}](ctx, c, http.MethodGet, "/sidecars/all", nil)
	if err != nil {
		return nil, err
	}
	return uniqueMatch(list.Sidecars, name, "sidecars", "node name", func(s *Sidecar) string { return s.NodeName })
}

// SetSidecarManualAssignments replaces the manual assignments of a
// sidecar; its tag-based ones stay. Graylog answers 404 for a node ID no
// sidecar has registered with, or a configuration that doesn't exist or
// isn't for the given collector.
// Endpoint: PUT /sidecars/configurations
func (c *GraylogClient) SetSidecarManualAssignments(ctx context.Context, nodeID string, assignments []SidecarAssignment) error {
	request := make([]SidecarAssignment, 0, len(assignments))
	for _, a := range assignments {
		request = append(request, SidecarAssignment{CollectorID: a.CollectorID, ConfigurationID: a.ConfigurationID, AssignedFromTags: []string{}})
	}
	body := map[string]any{"nodes": []map[string]any{{"node_id": nodeID, "assignments": request}}}
	if err := c.doNoContent(ctx, http.MethodPut, "/sidecars/configurations", body, accept(http.StatusAccepted, http.StatusOK, http.StatusNoContent)); err != nil {
		return fmt.Errorf("assigning configurations to sidecar %s: %w", nodeID, err)
	}
	return nil
}
