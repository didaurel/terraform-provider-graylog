// sidecar_collectors.go - CRUD methods for Graylog sidecar collectors
//
// A collector defines a log shipper the Graylog Sidecar can run
// (filebeat, winlogbeat, nxlog... Graylog ships those) for one operating
// system (CollectorResource, 7.x). Name + OS is unique.
package client

import (
	"context"
	"net/http"
	"net/url"
)

const sidecarCollectorsPath = "/sidecar/collectors"

// SidecarCollector represents a Graylog sidecar collector.
type SidecarCollector struct {
	ID                   string `json:"id,omitempty"`
	Name                 string `json:"name"`
	ServiceType          string `json:"service_type"`
	NodeOperatingSystem  string `json:"node_operating_system"`
	ExecutablePath       string `json:"executable_path"`
	ExecuteParameters    string `json:"execute_parameters"`
	ValidationParameters string `json:"validation_parameters"`
	DefaultTemplate      string `json:"default_template"`
}

type sidecarCollectorsResponse struct {
	Collectors []SidecarCollector `json:"collectors"`
}

// ListSidecarCollectors returns every collector (the endpoint isn't
// paginated). Endpoint: GET /sidecar/collectors
func (c *GraylogClient) ListSidecarCollectors(ctx context.Context) ([]SidecarCollector, error) {
	list, err := doJSON[sidecarCollectorsResponse](ctx, c, http.MethodGet, sidecarCollectorsPath, nil)
	if err != nil {
		return nil, err
	}
	return list.Collectors, nil
}

// GetSidecarCollectorByNameAndOS finds the collector with that name for
// that operating system; nil if there's none. Graylog keeps name + OS
// unique, but an error is returned if several match anyway.
func (c *GraylogClient) GetSidecarCollectorByNameAndOS(ctx context.Context, name, operatingSystem string) (*SidecarCollector, error) {
	collectors, err := c.ListSidecarCollectors(ctx)
	if err != nil {
		return nil, err
	}
	var forOS []SidecarCollector
	for _, collector := range collectors {
		if collector.NodeOperatingSystem == operatingSystem {
			forOS = append(forOS, collector)
		}
	}
	return uniqueMatch(forOS, name, "sidecar collectors for "+operatingSystem, "name",
		func(s *SidecarCollector) string { return s.Name })
}

// GetSidecarCollector retrieves a collector by ID; nil if there's none.
// Endpoint: GET /sidecar/collectors/{id}
func (c *GraylogClient) GetSidecarCollector(ctx context.Context, id string) (*SidecarCollector, error) {
	return doJSON[SidecarCollector](ctx, c, http.MethodGet, sidecarCollectorsPath+"/"+url.PathEscape(id), nil, notFoundIsNil())
}

// CreateSidecarCollector creates a collector. Graylog answers 400 with
// its validation errors for an invalid one (name characters, OS, a
// "svc" service type outside Windows, a duplicate name + OS...).
// Endpoint: POST /sidecar/collectors
func (c *GraylogClient) CreateSidecarCollector(ctx context.Context, collector *SidecarCollector) (*SidecarCollector, error) {
	return doJSON[SidecarCollector](ctx, c, http.MethodPost, sidecarCollectorsPath, collector.request())
}

// UpdateSidecarCollector updates a collector and returns it as saved.
// The body carries the id, as for configuration variables: a duplicate
// check that only leaves out the object whose id is in the body would
// otherwise see the collector conflict with itself (same name and OS).
// Endpoint: PUT /sidecar/collectors/{id}
func (c *GraylogClient) UpdateSidecarCollector(ctx context.Context, id string, collector *SidecarCollector) (*SidecarCollector, error) {
	body := *collector
	body.ID = id
	return doJSON[SidecarCollector](ctx, c, http.MethodPut, sidecarCollectorsPath+"/"+url.PathEscape(id), body)
}

// DeleteSidecarCollector deletes a collector. Graylog answers 202, or
// 304 Not Modified when there was nothing to delete (treated as already
// gone, like a 404), and 400 while a configuration still uses it.
// Endpoint: DELETE /sidecar/collectors/{id}
func (c *GraylogClient) DeleteSidecarCollector(ctx context.Context, id string) error {
	return c.doNoContent(ctx, http.MethodDelete, sidecarCollectorsPath+"/"+url.PathEscape(id), nil,
		deleteSidecarObjectStatuses, notFoundIsOK())
}

// request is the body for create: the same fields without id.
func (s *SidecarCollector) request() SidecarCollector {
	r := *s
	r.ID = ""
	return r
}
