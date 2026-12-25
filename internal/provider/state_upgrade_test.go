package provider

import (
	"context"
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
