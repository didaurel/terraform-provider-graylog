package client

import (
	"context"
	"net/http"
	"testing"
)

func TestCreateSidecarConfigurationBody(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"POST /sidecar/configurations": {http.StatusOK, `{"id":"cf1","collector_id":"c1","name":"n","color":"#ffffff","template":"t","tags":[]}`},
	})
	// nil tags are sent as [], not null.
	got, err := c.CreateSidecarConfiguration(context.Background(), &SidecarConfiguration{ID: "ignored", CollectorID: "c1", Name: "n", Color: "#ffffff", Template: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "cf1" {
		t.Errorf("created = %+v", got)
	}
	expectRequests(t, s, `POST /sidecar/configurations {"collector_id":"c1","name":"n","color":"#ffffff","template":"t","tags":[]}`)
}

func TestSidecarConfigurationVariables(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"GET /sidecar/configuration_variables": {http.StatusOK, `[
			{"id":"v1","name":"log_dir","description":null,"content":"/var/log"},
			{"id":"v2","name":"other","description":"d","content":"x"}]`},
		"POST /sidecar/configuration_variables":      {http.StatusOK, `{"id":"v3","name":"n","description":"","content":"c"}`},
		"DELETE /sidecar/configuration_variables/v1": {http.StatusNotModified, ``},
	})
	ctx := context.Background()

	// No GET by id: found in the list; Graylog's null description is "".
	got, err := c.GetSidecarConfigurationVariable(ctx, "v1")
	if err != nil || got == nil || got.Name != "log_dir" || got.Description != "" {
		t.Errorf("GetSidecarConfigurationVariable(v1) = (%+v, %v)", got, err)
	}
	if got, err := c.GetSidecarConfigurationVariable(ctx, "gone"); err != nil || got != nil {
		t.Errorf("GetSidecarConfigurationVariable(gone) = (%+v, %v), want (nil, nil)", got, err)
	}
	if _, err := c.CreateSidecarConfigurationVariable(ctx, &SidecarConfigurationVariable{ID: "ignored", Name: "n", Content: "c"}); err != nil {
		t.Fatal(err)
	}
	// 304: nothing to delete, already gone.
	if err := c.DeleteSidecarConfigurationVariable(ctx, "v1"); err != nil {
		t.Errorf("DELETE 304: %v", err)
	}
	expectRequests(t, s,
		"GET /sidecar/configuration_variables",
		"GET /sidecar/configuration_variables",
		`POST /sidecar/configuration_variables {"name":"n","description":"","content":"c"}`,
		"DELETE /sidecar/configuration_variables/v1",
	)
}

// The PUT body carries the path's id, so that Graylog's name-conflict check
// leaves the variable itself out.
func TestUpdateSidecarConfigurationVariableBody(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"PUT /sidecar/configuration_variables/v1": {http.StatusOK, `{"id":"v1","name":"n","description":"d","content":"c"}`},
	})
	if _, err := c.UpdateSidecarConfigurationVariable(context.Background(), "v1", &SidecarConfigurationVariable{Name: "n", Description: "d", Content: "c"}); err != nil {
		t.Fatal(err)
	}
	expectRequests(t, s, `PUT /sidecar/configuration_variables/v1 {"id":"v1","name":"n","description":"d","content":"c"}`)
}
