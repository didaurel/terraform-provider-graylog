package client

import (
	"context"
	"net/http"
	"testing"
)

func TestUpdateMessageProcessorsConfig(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"PUT /system/messageprocessors/config": {http.StatusOK, `{"processor_order":[],"disabled_processors":[]}`},
		"GET /system/messageprocessors/config": {http.StatusOK, `{"processor_order":[
			{"name":"Pipeline Processor","class_name":"p.Pipeline"},
			{"name":"Message Filter Chain","class_name":"m.Filter"}],
			"disabled_processors":[]}`},
	})
	// nil slices are sent as [], and the stored configuration is read back
	// (the PUT only echoes the request).
	got, err := c.UpdateMessageProcessorsConfig(context.Background(), &MessageProcessorsConfig{
		ProcessorOrder: []MessageProcessorDescriptor{{Name: "Pipeline Processor", ClassName: "p.Pipeline"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if names := got.ClassNames(); len(names) != 2 || names[0] != "p.Pipeline" || names[1] != "m.Filter" {
		t.Errorf("ClassNames() = %v", names)
	}
	expectRequests(t, s,
		`PUT /system/messageprocessors/config {"processor_order":[{"name":"Pipeline Processor","class_name":"p.Pipeline"}],"disabled_processors":[]}`,
		"GET /system/messageprocessors/config",
	)
}
