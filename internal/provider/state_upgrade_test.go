package provider

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// upgradeLookupCacheV0 runs graylog_lookup_cache's v0 upgrader on raw.
func upgradeLookupCacheV0(t *testing.T, raw string) (map[string]tftypes.Value, *resource.UpgradeStateResponse) {
	t.Helper()
	ctx := context.Background()
	r := &lookupCacheResource{}
	upgrader := r.UpgradeState(ctx)[0]

	resp := &resource.UpgradeStateResponse{}
	upgrader.StateUpgrader(ctx, resource.UpgradeStateRequest{RawState: &tfprotov6.RawState{JSON: []byte(raw)}}, resp)
	if resp.Diagnostics.HasError() {
		return nil, resp
	}
	if resp.DynamicValue == nil {
		t.Fatal("no DynamicValue and no error")
	}

	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	val, err := resp.DynamicValue.Unmarshal(schemaResp.Schema.Type().TerraformType(ctx))
	if err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	attrs := map[string]tftypes.Value{}
	if err := val.As(&attrs); err != nil {
		t.Fatalf("As: %v", err)
	}
	return attrs, resp
}

func TestRawStateUpgraderRenames(t *testing.T) {
	attrs, resp := upgradeLookupCacheV0(t, `{"id":"abc","title":"t","description":"","name":"n","config":"{\"type\":\"none\"}"}`)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	var configuration, id string
	if err := attrs["configuration"].As(&configuration); err != nil {
		t.Fatal(err)
	}
	if err := attrs["id"].As(&id); err != nil {
		t.Fatal(err)
	}
	if configuration != `{"type":"none"}` || id != "abc" {
		t.Errorf("configuration = %q, id = %q", configuration, id)
	}
	// content_pack is absent from the raw state: decoded as null.
	if !attrs["content_pack"].IsNull() {
		t.Errorf("content_pack = %v, want null", attrs["content_pack"])
	}
}

func TestRawStateUpgraderErrors(t *testing.T) {
	tests := map[string]string{
		"leftover unknown attribute": `{"id":"abc","name":"n","config":"{}","bogus":1}`,
		"both old and new name":      `{"id":"abc","name":"n","config":"{}","configuration":"{}"}`,
		"not JSON":                   `nope`,
	}
	for name, raw := range tests {
		t.Run(name, func(t *testing.T) {
			_, resp := upgradeLookupCacheV0(t, raw)
			if !resp.Diagnostics.HasError() {
				t.Fatal("expected an error diagnostic")
			}
			if got := resp.Diagnostics[0].Summary(); !strings.Contains(got, "Unable to upgrade state") {
				t.Errorf("summary = %q", got)
			}
		})
	}
}

func TestStateTransforms(t *testing.T) {
	streamV0 := chain(
		convertAttribute("disabled", "enabled", invertBool),
		renameAttributes(map[string]string{"is_default": "default"}),
	)
	eventDefV0 := chain(
		renameAttributes(v0ConfigRename),
		convertAttribute("state", "enabled", enabledFromState),
	)
	tests := []struct {
		name      string
		transform func(rawState) error
		in        string
		want      string // JSON of the result; empty means an error is expected
	}{
		{"stream paused", streamV0, `{"disabled":true,"is_default":false}`, `{"default":false,"enabled":false}`},
		{"stream active", streamV0, `{"disabled":false,"is_default":true}`, `{"default":true,"enabled":true}`},
		{"null kept as null", streamV0, `{"disabled":null}`, `{"enabled":null}`},
		{"missing key is fine", streamV0, `{"id":"x"}`, `{"id":"x"}`},
		{"not a boolean", streamV0, `{"disabled":"yes"}`, ""},
		{"event definition disabled", eventDefV0, `{"config":"{}","state":"DISABLED"}`, `{"configuration":"{}","enabled":false}`},
		{"event definition enabled", eventDefV0, `{"state":"ENABLED"}`, `{"enabled":true}`},
		{"unknown state value", eventDefV0, `{"state":"PAUSED"}`, ""},
		{"new name already present", eventDefV0, `{"state":"ENABLED","enabled":true}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var state rawState
			if err := json.Unmarshal([]byte(tt.in), &state); err != nil {
				t.Fatal(err)
			}
			err := tt.transform(state)
			if tt.want == "" {
				if err == nil {
					t.Fatalf("expected an error, got state %v", state)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			got, _ := json.Marshal(state)
			if string(got) != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}
