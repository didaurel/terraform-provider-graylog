package client

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestSidecarRequests(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"GET /sidecars/n1": {http.StatusOK, `{"node_id":"n1","node_name":"web-1","active":true,"last_seen":"2026-12-31T10:00:00.000Z",
			"node_details":{"operating_system":"Linux","tags":["web"]},
			"assignments":[{"collector_id":"c1","configuration_id":"cf1","assigned_from_tags":[]},
				{"collector_id":"c1","configuration_id":"cf2","assigned_from_tags":["web"]}]}`},
		"GET /sidecars/all": {http.StatusOK, `{"total":3,"sidecars":[{"node_id":"n1","node_name":"web-1"},
			{"node_id":"n2","node_name":"dup"},{"node_id":"n3","node_name":"dup"}]}`},
		"PUT /sidecars/configurations": {http.StatusAccepted, ``},
	})
	ctx := context.Background()

	sidecar, err := c.GetSidecar(ctx, "n1")
	if err != nil || sidecar == nil || sidecar.NodeDetails.OperatingSystem != "Linux" || len(sidecar.Assignments) != 2 ||
		!sidecar.Assignments[0].Manual() || sidecar.Assignments[1].Manual() {
		t.Errorf("GetSidecar = (%+v, %v)", sidecar, err)
	}
	if got, err := c.GetSidecar(ctx, "gone"); err != nil || got != nil {
		t.Errorf("GetSidecar(gone) = (%+v, %v), want (nil, nil)", got, err)
	}
	if got, err := c.GetSidecarByName(ctx, "web-1"); err != nil || got == nil || got.NodeID != "n1" {
		t.Errorf("GetSidecarByName(web-1) = (%+v, %v)", got, err)
	}
	if _, err := c.GetSidecarByName(ctx, "dup"); err == nil || !strings.Contains(err.Error(), "2 sidecars match node name") {
		t.Errorf("GetSidecarByName(dup) err = %v", err)
	}
	// Sent as manual assignments, whatever assigned_from_tags held.
	if err := c.SetSidecarManualAssignments(ctx, "n1", []SidecarAssignment{{CollectorID: "c1", ConfigurationID: "cf1", AssignedFromTags: []string{"x"}}}); err != nil {
		t.Fatal(err)
	}
	if err := c.SetSidecarManualAssignments(ctx, "n1", nil); err != nil {
		t.Fatal(err)
	}
	expectRequests(t, s,
		"GET /sidecars/n1",
		"GET /sidecars/gone",
		"GET /sidecars/all",
		"GET /sidecars/all",
		`PUT /sidecars/configurations {"nodes":[{"assignments":[{"collector_id":"c1","configuration_id":"cf1","assigned_from_tags":[]}],"node_id":"n1"}]}`,
		`PUT /sidecars/configurations {"nodes":[{"assignments":[],"node_id":"n1"}]}`,
	)
}
