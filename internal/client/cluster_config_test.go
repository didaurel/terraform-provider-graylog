package client

import (
	"context"
	"net/http"
	"testing"
)

const testConfigClass = "org.graylog.plugins.sidecar.system.SidecarConfiguration"

func TestClusterConfig(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"GET /system/cluster_config/" + testConfigClass:    {http.StatusOK, `{"sidecar_send_status":true,"sidecar_update_interval":"PT30S"}`},
		"PUT /system/cluster_config/" + testConfigClass:    {http.StatusAccepted, `{"sidecar_send_status":false}`},
		"GET /system/cluster_config/org.graylog2.Unset":    {http.StatusNoContent, ``},
		"DELETE /system/cluster_config/" + testConfigClass: {http.StatusNoContent, ``},
	})
	ctx := context.Background()

	got, err := c.GetClusterConfig(ctx, testConfigClass)
	if err != nil || got["sidecar_send_status"] != true || got["sidecar_update_interval"] != "PT30S" {
		t.Errorf("GetClusterConfig = (%v, %v)", got, err)
	}
	// 204: nothing stored.
	if got, err := c.GetClusterConfig(ctx, "org.graylog2.Unset"); err != nil || got != nil {
		t.Errorf("GetClusterConfig(unset) = (%v, %v), want (nil, nil)", got, err)
	}
	if err := c.UpdateClusterConfig(ctx, testConfigClass, map[string]any{"sidecar_send_status": false}); err != nil {
		t.Errorf("UpdateClusterConfig: %v", err)
	}
	if err := c.DeleteClusterConfig(ctx, testConfigClass); err != nil {
		t.Errorf("DeleteClusterConfig: %v", err)
	}
	expectRequests(t, s,
		"GET /system/cluster_config/"+testConfigClass,
		"GET /system/cluster_config/org.graylog2.Unset",
		"PUT /system/cluster_config/"+testConfigClass+` {"sidecar_send_status":false}`,
		"DELETE /system/cluster_config/"+testConfigClass,
	)
}

func TestGetClusterConfigNull(t *testing.T) {
	_, c := newRouteServer(t, map[string]route{
		"GET /system/cluster_config/org.graylog2.Null": {http.StatusOK, `null`},
	})
	if got, err := c.GetClusterConfig(context.Background(), "org.graylog2.Null"); err != nil || got != nil {
		t.Errorf("GetClusterConfig(null) = (%v, %v), want (nil, nil)", got, err)
	}
}
