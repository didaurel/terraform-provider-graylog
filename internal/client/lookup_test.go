package client

// Every Get*ByTitle / Get*ByName: an exact, case-sensitive match on the
// listed objects, nil (no error) when nothing matches, and an error asking
// for the ID when several do (data sources must not pick one at random).

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestLookupByTitle(t *testing.T) {
	// Alpha matches once (alpha differs in case), Beta twice.
	items := func(field string) string {
		return fmt.Sprintf(`[{"id":"a","%[1]s":"Alpha"},{"id":"b1","%[1]s":"Beta"},{"id":"b2","%[1]s":"Beta"},{"id":"c","%[1]s":"alpha"}]`, field)
	}
	paged := func(key, field string) string { return fmt.Sprintf(`{"total":4,%q:%s}`, key, items(field)) }
	object := func(key, field string) string { return fmt.Sprintf(`{%q:%s}`, key, items(field)) }

	type lookup func(ctx context.Context, c *GraylogClient, title string) (id string, found bool, err error)

	tests := []struct {
		name string
		path string
		body string
		get  lookup
		kind string // in the ambiguity error
	}{
		{"authentication backend", "/system/authentication/services/backends", paged("backends", "title"),
			func(ctx context.Context, c *GraylogClient, s string) (string, bool, error) {
				v, err := c.GetAuthenticationBackendByTitle(ctx, s)
				if v == nil {
					return "", false, err
				}
				return v.ID, true, err
			}, "authentication backends"},
		{"event definition", "/events/definitions", paged("event_definitions", "title"),
			func(ctx context.Context, c *GraylogClient, s string) (string, bool, error) {
				v, err := c.GetEventDefinitionByTitle(ctx, s)
				if v == nil {
					return "", false, err
				}
				return v.ID, true, err
			}, "event definitions"},
		{"event notification", "/events/notifications", paged("notifications", "title"),
			func(ctx context.Context, c *GraylogClient, s string) (string, bool, error) {
				v, err := c.GetEventNotificationByTitle(ctx, s)
				if v == nil {
					return "", false, err
				}
				return v.ID, true, err
			}, "event notifications"},
		{"extractor", "/system/inputs/in1/extractors", object("extractors", "title"),
			func(ctx context.Context, c *GraylogClient, s string) (string, bool, error) {
				v, err := c.GetExtractorByTitle(ctx, "in1", s)
				if v == nil {
					return "", false, err
				}
				return v.ID, true, err
			}, "extractors on input in1"},
		{"grok pattern", "/system/grok", object("patterns", "name"),
			func(ctx context.Context, c *GraylogClient, s string) (string, bool, error) {
				v, err := c.GetGrokPatternByName(ctx, s)
				if v == nil {
					return "", false, err
				}
				return v.ID, true, err
			}, "grok patterns"},
		{"index set", "/system/indices/index_sets", object("index_sets", "title"),
			func(ctx context.Context, c *GraylogClient, s string) (string, bool, error) {
				v, err := c.GetIndexSetByTitle(ctx, s)
				if v == nil {
					return "", false, err
				}
				return v.ID, true, err
			}, "index sets"},
		{"input", "/system/inputs", object("inputs", "title"),
			func(ctx context.Context, c *GraylogClient, s string) (string, bool, error) {
				v, err := c.GetInputByTitle(ctx, s)
				if v == nil {
					return "", false, err
				}
				return v.ID, true, err
			}, "inputs"},
		{"lookup cache", "/system/lookup/caches", paged("caches", "title"),
			func(ctx context.Context, c *GraylogClient, s string) (string, bool, error) {
				v, err := c.GetCacheByTitle(ctx, s)
				if v == nil {
					return "", false, err
				}
				return v.ID, true, err
			}, "caches"},
		{"lookup data adapter", "/system/lookup/adapters", paged("data_adapters", "title"),
			func(ctx context.Context, c *GraylogClient, s string) (string, bool, error) {
				v, err := c.GetDataAdapterByTitle(ctx, s)
				if v == nil {
					return "", false, err
				}
				return v.ID, true, err
			}, "data adapters"},
		{"lookup table", "/system/lookup/tables", paged("lookup_tables", "title"),
			func(ctx context.Context, c *GraylogClient, s string) (string, bool, error) {
				v, err := c.GetLookupTableByTitle(ctx, s)
				if v == nil {
					return "", false, err
				}
				return v.ID, true, err
			}, "lookup tables"},
		{"output", "/system/outputs", object("outputs", "title"),
			func(ctx context.Context, c *GraylogClient, s string) (string, bool, error) {
				v, err := c.GetOutputByTitle(ctx, s)
				if v == nil {
					return "", false, err
				}
				return v.ID, true, err
			}, "outputs"},
		{"pipeline", "/system/pipelines/pipeline", items("title"),
			func(ctx context.Context, c *GraylogClient, s string) (string, bool, error) {
				v, err := c.GetPipelineByTitle(ctx, s)
				if v == nil {
					return "", false, err
				}
				return v.ID, true, err
			}, "pipelines"},
		{"pipeline rule", "/system/pipelines/rule", items("title"),
			func(ctx context.Context, c *GraylogClient, s string) (string, bool, error) {
				v, err := c.GetPipelineRuleByTitle(ctx, s)
				if v == nil {
					return "", false, err
				}
				return v.ID, true, err
			}, "pipeline rules"},
		{"stream", "/streams", object("streams", "title"),
			func(ctx context.Context, c *GraylogClient, s string) (string, bool, error) {
				v, err := c.GetStreamByTitle(ctx, s)
				if v == nil {
					return "", false, err
				}
				return v.ID, true, err
			}, "streams"},
		{"token", "/users/u1/tokens", object("tokens", "name"),
			func(ctx context.Context, c *GraylogClient, s string) (string, bool, error) {
				v, err := c.GetTokenByName(ctx, "u1", s)
				if v == nil {
					return "", false, err
				}
				return v.ID, true, err
			}, "tokens for user u1"},
	}

	ctx := context.Background()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, c := newRouteServer(t, map[string]route{"GET " + tt.path: {http.StatusOK, tt.body}})

			id, found, err := tt.get(ctx, c, "Alpha")
			if err != nil || !found || id != "a" {
				t.Errorf("Alpha: got %q, %v, %v; want the exact-case match a", id, found, err)
			}

			if _, found, err := tt.get(ctx, c, "Gamma"); err != nil || found {
				t.Errorf("Gamma: got found = %v, %v; want nil, nil", found, err)
			}

			_, found, err = tt.get(ctx, c, "Beta")
			if found || err == nil {
				t.Fatalf("Beta: got found = %v, %v; want an ambiguity error", found, err)
			}
			if want := "2 " + tt.kind + " match"; !strings.HasPrefix(err.Error(), want) || !strings.Contains(err.Error(), "use id instead") {
				t.Errorf("Beta: error %q, want it to start with %q and suggest the ID", err, want)
			}
		})
	}
}
