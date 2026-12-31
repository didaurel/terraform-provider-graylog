package client

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestDashboardRequests(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"POST /views/search": {http.StatusCreated, `{"id":"s1","queries":[],"parameters":[]}`},
		"POST /views":        {http.StatusOK, `{"id":"v1","type":"DASHBOARD","title":"t","search_id":"s1"}`},
		"GET /views/v1":      {http.StatusOK, `{"id":"v1","type":"DASHBOARD","owner":"admin"}`},
		"GET /views/gone":    {http.StatusNotFound, `{"message":"not found"}`},
		"PUT /views/v1":      {http.StatusOK, `{"id":"v1"}`},
		"DELETE /views/v1":   {http.StatusNotFound, `{"message":"not found"}`},
	})
	ctx := context.Background()

	// The search's id is Graylog's to choose.
	id, err := c.CreateSearch(ctx, map[string]any{"id": "ignored", "queries": []any{}})
	if err != nil || id != "s1" {
		t.Fatalf("CreateSearch = (%q, %v)", id, err)
	}
	if _, err := c.CreateView(ctx, map[string]any{"type": ViewTypeDashboard, "title": "t", "search_id": id}); err != nil {
		t.Fatal(err)
	}
	if view, err := c.GetView(ctx, "v1"); err != nil || view["owner"] != "admin" {
		t.Errorf("GetView = (%v, %v)", view, err)
	}
	if view, err := c.GetView(ctx, "gone"); err != nil || view != nil {
		t.Errorf("GetView(gone) = (%v, %v), want (nil, nil)", view, err)
	}
	// The body's id must match the path's.
	if _, err := c.UpdateView(ctx, "v1", map[string]any{"title": "u", "owner": "admin"}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteView(ctx, "v1"); err != nil {
		t.Errorf("DeleteView 404: %v", err)
	}
	expectRequests(t, s,
		`POST /views/search {"queries":[]}`,
		`POST /views {"entity":{"search_id":"s1","title":"t","type":"DASHBOARD"}}`,
		"GET /views/v1",
		"GET /views/gone",
		`PUT /views/v1 {"entity":{"id":"v1","owner":"admin","title":"u"}}`,
		"DELETE /views/v1",
	)
}

// GetViewIDByTitle lists the endpoint of the view type, and reports zero,
// one or several matches.
func TestGetViewIDByTitle(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"GET /dashboards": {http.StatusOK, `{"total":3,"pagination":{"total":3},"elements":[
			{"id":"d1","type":"DASHBOARD","title":"Ops"},
			{"id":"d2","type":"DASHBOARD","title":"Dup"},
			{"id":"d3","type":"DASHBOARD","title":"Dup"}]}`},
		"GET /search/saved": {http.StatusOK, `{"total":1,"elements":[{"id":"s1","type":"SEARCH","title":"Ops"}]}`},
	})
	ctx := context.Background()
	if id, err := c.GetViewIDByTitle(ctx, ViewTypeDashboard, "Ops"); err != nil || id != "d1" {
		t.Errorf("dashboard Ops = (%q, %v), want d1", id, err)
	}
	if id, err := c.GetViewIDByTitle(ctx, ViewTypeSearch, "Ops"); err != nil || id != "s1" {
		t.Errorf("saved search Ops = (%q, %v), want s1", id, err)
	}
	if id, err := c.GetViewIDByTitle(ctx, ViewTypeDashboard, "None"); err != nil || id != "" {
		t.Errorf("dashboard None = (%q, %v), want (\"\", nil)", id, err)
	}
	if _, err := c.GetViewIDByTitle(ctx, ViewTypeDashboard, "Dup"); err == nil || !strings.Contains(err.Error(), "2 dashboards match title \"Dup\"") {
		t.Errorf("dashboard Dup err = %v", err)
	}
	expectRequests(t, s,
		"GET /dashboards?page=1&per_page=100",
		"GET /search/saved?page=1&per_page=100",
		"GET /dashboards?page=1&per_page=100",
		"GET /dashboards?page=1&per_page=100",
	)
}
