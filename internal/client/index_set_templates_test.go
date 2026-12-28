package client

import (
	"context"
	"net/http"
	"testing"
)

const templatesPath = "/system/indices/index_sets/templates"

// TestCreateIndexSetTemplateBody checks the create body: title,
// description and index_set_config with the strategies at its top level,
// and none of the read-only fields.
func TestCreateIndexSetTemplateBody(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"POST " + templatesPath: {http.StatusOK, `{"id":"t1","title":"T","built_in":false,"default":false,"index_set_config":{"shards":1}}`},
	})
	tpl := NewIndexSetTemplate("T", "", 1, 0, "standard")
	tpl.Default, tpl.BuiltIn = true, true // read-only: must not be sent
	tpl.IndexSetConfig.SetDataTiering(DataTieringHotOnly, "P5D", "P7D")
	got, err := c.CreateIndexSetTemplate(context.Background(), tpl)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "t1" {
		t.Errorf("created id = %q", got.ID)
	}
	expectRequests(t, s, `POST `+templatesPath+` {"title":"T","description":"","index_set_config":{"shards":1,"replicas":0,"index_analyzer":"standard",`+
		`"field_type_refresh_interval":5000,"index_optimization_max_num_segments":1,"index_optimization_disabled":false,`+
		`"use_legacy_rotation":false,"data_tiering":{"type":"hot_only","index_lifetime_min":"P5D","index_lifetime_max":"P7D"}}}`)
}

// TestUpdateIndexSetTemplateReadsBack checks the update (204, no body)
// is followed by a GET, whose result is returned.
func TestUpdateIndexSetTemplateReadsBack(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"PUT " + templatesPath + "/t1": {http.StatusNoContent, ``},
		"GET " + templatesPath + "/t1": {http.StatusOK, `{"id":"t1","title":"From GET","default":true,"index_set_config":{"shards":2,` +
			`"rotation_strategy_class":"org.graylog2.indexer.rotation.strategies.MessageCountRotationStrategy",` +
			`"rotation_strategy":{"type":"org.graylog2.indexer.rotation.strategies.MessageCountRotationStrategyConfig","max_docs_per_index":10},` +
			`"use_legacy_rotation":true,"data_tiering":null}}`},
	})
	tpl := NewIndexSetTemplate("T", "d", 2, 0, "standard")
	if err := tpl.IndexSetConfig.SetRotation(RotationCount, IndexSetRotationStrategy{MaxDocsPerIndex: 10}); err != nil {
		t.Fatal(err)
	}
	if err := tpl.IndexSetConfig.SetRetention(RetentionDelete, 3); err != nil {
		t.Fatal(err)
	}
	got, err := c.UpdateIndexSetTemplate(context.Background(), "t1", tpl)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Title != "From GET" || !got.Default || got.IndexSetConfig.RotationName() != RotationCount || got.IndexSetConfig.UsesDataTiering() {
		t.Errorf("update returned %+v", got)
	}
	r := s.recorded()
	if len(r) != 2 || r[1] != "GET "+templatesPath+"/t1" {
		t.Errorf("requests = %q", r)
	}
}

func TestIndexSetTemplateNotFound(t *testing.T) {
	_, c := newRouteServer(t, nil)
	got, err := c.GetIndexSetTemplate(context.Background(), "gone")
	if got != nil || err != nil {
		t.Errorf("GET 404 = (%v, %v), want (nil, nil)", got, err)
	}
	if err := c.DeleteIndexSetTemplate(context.Background(), "gone"); err != nil {
		t.Errorf("DELETE 404 = %v, want nil", err)
	}
	// Update of a vanished template: the PUT 404 is an error.
	if _, err := c.UpdateIndexSetTemplate(context.Background(), "gone", NewIndexSetTemplate("T", "", 1, 0, "standard")); err == nil {
		t.Error("PUT 404: no error")
	}
}
