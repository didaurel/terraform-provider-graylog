// cluster_config.go - generic access to Graylog's cluster configuration
// entries
//
// Each entry is a JSON object stored under the name of the Java class it
// deserializes to (ClusterConfigResource, 7.x). A GET answers 204 when
// nothing is stored (Graylog then uses the class's defaults) and 404 for
// an unknown class. A PUT replaces the whole object: Graylog fills the
// properties it leaves out with defaults, or refuses it (400 "Couldn't
// parse cluster configuration") when a required one is missing.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

const clusterConfigPath = "/system/cluster_config/"

// GetClusterConfig returns the entry stored for class, or nil if there is
// none.
// Endpoint: GET /system/cluster_config/{class}
func (c *GraylogClient) GetClusterConfig(ctx context.Context, class string) (map[string]any, error) {
	resp, err := c.send(ctx, http.MethodGet, clusterConfigPath+url.PathEscape(class), nil, []requestOption{accept(http.StatusOK, http.StatusNoContent)})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if trimmed := bytes.TrimSpace(body); len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, nil
	}
	var config map[string]any
	if err := json.Unmarshal(body, &config); err != nil {
		return nil, fmt.Errorf("error decoding cluster config %s: %w", class, err)
	}
	return config, nil
}

// UpdateClusterConfig stores config as the entry for class, replacing it.
// Graylog answers 202.
// Endpoint: PUT /system/cluster_config/{class}
func (c *GraylogClient) UpdateClusterConfig(ctx context.Context, class string, config map[string]any) error {
	if config == nil {
		config = map[string]any{}
	}
	return c.doNoContent(ctx, http.MethodPut, clusterConfigPath+url.PathEscape(class), config, accept(http.StatusAccepted, http.StatusOK, http.StatusNoContent))
}

// DeleteClusterConfig removes the entry stored for class: Graylog then
// uses the class's defaults. Deleting an entry that isn't stored succeeds.
// Endpoint: DELETE /system/cluster_config/{class}
func (c *GraylogClient) DeleteClusterConfig(ctx context.Context, class string) error {
	return c.doNoContent(ctx, http.MethodDelete, clusterConfigPath+url.PathEscape(class), nil, accept(http.StatusNoContent, http.StatusOK, http.StatusAccepted))
}
