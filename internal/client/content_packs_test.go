package client

import (
	"context"
	"net/http"
	"reflect"
	"testing"
)

func TestContentPackRequests(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"POST /system/content_packs":        {http.StatusCreated, ``},
		"GET /system/content_packs/p1/2":    {http.StatusOK, `{"content_pack":{"v":"1","id":"p1","rev":2,"name":"Pack"},"constraints_result":[]}`},
		"DELETE /system/content_packs/p1/2": {http.StatusNoContent, ``},
		"POST /system/content_packs/p1/2/installations": {http.StatusOK, `{"_id":"i1","content_pack_id":"p1","content_pack_revision":2,"comment":"c",
			"parameters":{"port":{"@type":"integer","@value":5044}},
			"entities":[{"id":"g1","content_pack_entity_id":"e1","title":"TF_ACC","type":{"name":"grok_pattern","version":"1"},"found_on_system":false}]}`},
	})
	ctx := context.Background()

	if err := c.CreateContentPack(ctx, map[string]any{"v": "1", "id": "p1", "rev": 2}); err != nil {
		t.Fatalf("create: %v", err)
	}
	pack, err := c.GetContentPack(ctx, "p1", 2)
	if err != nil || pack["name"] != "Pack" {
		t.Errorf("get = (%v, %v), want the unwrapped content_pack", pack, err)
	}
	if pack, err := c.GetContentPack(ctx, "p1", 3); err != nil || pack != nil {
		t.Errorf("get missing = (%v, %v), want (nil, nil)", pack, err)
	}
	installation, err := c.InstallContentPack(ctx, "p1", 2, map[string]ValueReference{"port": {Type: "integer", Value: int64(5044)}}, "c")
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	want := ContentPackEntity{ID: "g1", ContentPackEntityID: "e1", Title: "TF_ACC", Type: map[string]any{"name": "grok_pattern", "version": "1"}}
	if installation.ID != "i1" || len(installation.Entities) != 1 || !reflect.DeepEqual(installation.Entities[0], want) || installation.Entities[0].TypeName() != "grok_pattern" {
		t.Errorf("installation = %+v", installation)
	}
	if err := c.DeleteContentPackRevision(ctx, "p1", 2); err != nil {
		t.Errorf("delete: %v", err)
	}
	expectRequests(t, s,
		`POST /system/content_packs {"id":"p1","rev":2,"v":"1"}`,
		"GET /system/content_packs/p1/2",
		"GET /system/content_packs/p1/3",
		`POST /system/content_packs/p1/2/installations {"entity":{"comment":"c","parameters":{"port":{"@type":"integer","@value":5044}}}}`,
		"DELETE /system/content_packs/p1/2",
	)
}

func TestContentPackInstallationLookupAndUninstall(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"GET /system/content_packs/p1/installations": {http.StatusOK, `{"total":2,"installations":[
			{"_id":"i1","content_pack_id":"p1","content_pack_revision":1},
			{"_id":"i2","content_pack_id":"p1","content_pack_revision":2}]}`},
		"DELETE /system/content_packs/p1/installations/i2": {http.StatusOK, `{"content_pack":{},"uninstalled":{
			"entities":[],"skipped_entities":[],
			"failed_entities":[{"id":"s1","title":"Stream A"},{"id":"s2"}]}}`},
	})
	ctx := context.Background()
	if got, err := c.GetContentPackInstallation(ctx, "p1", "i2"); err != nil || got == nil || got.ContentPackRevision != 2 {
		t.Errorf("get i2 = (%+v, %v)", got, err)
	}
	if got, err := c.GetContentPackInstallation(ctx, "p1", "gone"); err != nil || got != nil {
		t.Errorf("get gone = (%+v, %v), want (nil, nil)", got, err)
	}
	if got, err := c.GetContentPackInstallation(ctx, "no-pack", "i1"); err != nil || got != nil {
		t.Errorf("get with unknown pack = (%+v, %v), want (nil, nil)", got, err)
	}
	failed, err := c.UninstallContentPack(ctx, "p1", "i2")
	if err != nil || !reflect.DeepEqual(failed, []string{"Stream A", "s2"}) {
		t.Errorf("uninstall = (%v, %v), want the failed entities' titles (or IDs)", failed, err)
	}
	// Already uninstalled: not an error.
	if failed, err := c.UninstallContentPack(ctx, "p1", "gone"); err != nil || failed != nil {
		t.Errorf("uninstall gone = (%v, %v)", failed, err)
	}
	expectRequests(t, s,
		"GET /system/content_packs/p1/installations",
		"GET /system/content_packs/p1/installations",
		"GET /system/content_packs/no-pack/installations",
		"DELETE /system/content_packs/p1/installations/i2",
		"DELETE /system/content_packs/p1/installations/gone",
	)
}
