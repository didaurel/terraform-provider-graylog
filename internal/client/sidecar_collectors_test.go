package client

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestCreateSidecarCollectorBody(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"POST /sidecar/collectors": {http.StatusOK, `{"id":"c1","name":"vector","service_type":"exec","node_operating_system":"linux",` +
			`"executable_path":"/usr/bin/vector","execute_parameters":null,"validation_parameters":null,"default_template":null}`},
	})
	got, err := c.CreateSidecarCollector(context.Background(), &SidecarCollector{
		ID: "ignored", Name: "vector", ServiceType: "exec", NodeOperatingSystem: "linux", ExecutablePath: "/usr/bin/vector",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Graylog's nulls decode as "".
	if got.ID != "c1" || got.ExecuteParameters != "" || got.DefaultTemplate != "" {
		t.Errorf("created = %+v", got)
	}
	// No id in the body; empty optional strings are sent as "".
	expectRequests(t, s, `POST /sidecar/collectors {"name":"vector","service_type":"exec","node_operating_system":"linux",`+
		`"executable_path":"/usr/bin/vector","execute_parameters":"","validation_parameters":"","default_template":""}`)
}

func TestDeleteSidecarCollectorStatuses(t *testing.T) {
	for _, tt := range []struct {
		name    string
		resp    route
		wantErr string
	}{
		{"deleted", route{http.StatusAccepted, ``}, ""},
		{"nothing to delete: 304", route{http.StatusNotModified, ``}, ""},
		{"still in use", route{http.StatusBadRequest, `{"type":"ApiError","message":"Collector still in use, cannot delete."}`}, "still in use"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, c := newRouteServer(t, map[string]route{"DELETE /sidecar/collectors/c1": tt.resp})
			err := c.DeleteSidecarCollector(context.Background(), "c1")
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("err = %v, want nil", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("err = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
	// A 404 is "already gone" too.
	_, c := newRouteServer(t, nil)
	if err := c.DeleteSidecarCollector(context.Background(), "gone"); err != nil {
		t.Errorf("404: err = %v", err)
	}
}

func TestGetSidecarCollectorByNameAndOS(t *testing.T) {
	_, c := newRouteServer(t, map[string]route{
		"GET /sidecar/collectors": {http.StatusOK, `{"total":4,"collectors":[
			{"id":"l1","name":"filebeat","node_operating_system":"linux"},
			{"id":"w1","name":"filebeat","node_operating_system":"windows"},
			{"id":"d1","name":"dup","node_operating_system":"linux"},
			{"id":"d2","name":"dup","node_operating_system":"linux"}]}`},
	})
	ctx := context.Background()
	if got, err := c.GetSidecarCollectorByNameAndOS(ctx, "filebeat", "windows"); err != nil || got == nil || got.ID != "w1" {
		t.Errorf("filebeat/windows = (%+v, %v), want w1", got, err)
	}
	if got, err := c.GetSidecarCollectorByNameAndOS(ctx, "filebeat", "darwin"); err != nil || got != nil {
		t.Errorf("filebeat/darwin = (%+v, %v), want (nil, nil)", got, err)
	}
	if _, err := c.GetSidecarCollectorByNameAndOS(ctx, "dup", "linux"); err == nil || !strings.Contains(err.Error(), "2 sidecar collectors for linux match name") {
		t.Errorf("dup/linux err = %v", err)
	}
}

// The PUT body carries the path's id, so that a duplicate check leaving
// out the object in the body doesn't see the collector conflict with
// itself.
func TestUpdateSidecarCollectorBody(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"PUT /sidecar/collectors/c1": {http.StatusOK, `{"id":"c1","name":"vector","service_type":"exec","node_operating_system":"linux"}`},
	})
	if _, err := c.UpdateSidecarCollector(context.Background(), "c1", &SidecarCollector{Name: "vector", ServiceType: "exec", NodeOperatingSystem: "linux", ExecutablePath: "/usr/bin/vector"}); err != nil {
		t.Fatal(err)
	}
	expectRequests(t, s, `PUT /sidecar/collectors/c1 {"id":"c1","name":"vector","service_type":"exec","node_operating_system":"linux","executable_path":"/usr/bin/vector","execute_parameters":"","validation_parameters":"","default_template":""}`)
}
