package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func stringMap(values map[string]string) types.Map {
	if values == nil {
		return types.MapNull(types.StringType)
	}
	elements := make(map[string]attr.Value, len(values))
	for k, v := range values {
		elements[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, elements)
}

func installationModel(parameters map[string]string, version types.String) contentPackInstallationModel {
	return contentPackInstallationModel{
		ID: types.StringValue("inst"), PackID: types.StringValue("pack"), Rev: types.Int64Value(1),
		Parameters: stringMap(parameters), ParametersWO: types.MapNull(types.StringType), ParametersWOVersion: version,
		Comment: types.StringValue(""), UninstallOnDestroy: types.BoolValue(true),
		Entities: types.ListNull(types.ObjectType{AttrTypes: contentPackEntityAttrTypes}),
	}
}

func TestParameterChanges(t *testing.T) {
	v := types.StringValue
	null := types.StringNull()
	for _, tc := range []struct {
		name                     string
		state, plan              contentPackInstallationModel
		wantSecrets, wantCompare bool
	}{
		{"nothing changed", installationModel(map[string]string{"a": "1"}, v("1")), installationModel(map[string]string{"a": "1"}, v("1")), false, false},
		{"parameters changed", installationModel(map[string]string{"a": "1"}, null), installationModel(map[string]string{"a": "2"}, null), false, true},
		{"first version, after an import", installationModel(map[string]string{"a": "1", "pw": "s"}, null), installationModel(map[string]string{"a": "1"}, v("1")), false, true},
		{"new version", installationModel(map[string]string{"a": "1"}, v("1")), installationModel(map[string]string{"a": "1"}, v("2")), true, false},
		{"version removed", installationModel(map[string]string{"a": "1"}, v("1")), installationModel(map[string]string{"a": "1", "pw": "s"}, null), true, false},
		{"version unknown", installationModel(map[string]string{"a": "1"}, null), installationModel(map[string]string{"a": "1"}, types.StringUnknown()), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			secrets, compare := parameterChanges(tc.state, tc.plan)
			if secrets != tc.wantSecrets || compare != tc.wantCompare {
				t.Errorf("parameterChanges = %v, %v, want %v, %v", secrets, compare, tc.wantSecrets, tc.wantCompare)
			}
		})
	}
}

func TestInstalledParameters(t *testing.T) {
	pack := map[string]any{"parameters": []any{
		map[string]any{"name": "count", "type": "integer"},
		map[string]any{"name": "password", "type": "string", "default_value": ""},
	}}
	secrets := map[string]string{"password": "s"}
	planned := map[string]string{"count": "3", "password": "s"}

	// Installed with parameters_wo, then count is written out as before:
	// the secret is assumed unchanged.
	if got := installedParameters(map[string]string{"count": "3"}, secrets, false); !sameParameterValues(pack, got, planned) {
		t.Errorf("same version: installed %v differs from %v", got, planned)
	}
	// A first version compares with the state alone: the imported value.
	if got := installedParameters(map[string]string{"count": "3", "password": "s"}, secrets, true); !sameParameterValues(pack, got, planned) {
		t.Errorf("imported: installed %v differs from %v", got, planned)
	}
	if got := installedParameters(map[string]string{"count": "3", "password": "old"}, secrets, true); sameParameterValues(pack, got, planned) {
		t.Errorf("imported with another secret: installed %v equals %v", got, planned)
	}
	// The secret was installed at its default: a first version must
	// reinstall.
	if got := installedParameters(map[string]string{"count": "3"}, secrets, true); sameParameterValues(pack, got, planned) {
		t.Errorf("default secret: installed %v equals %v", got, planned)
	}
	if got := installedParameters(nil, secrets, false); got["password"] != "s" {
		t.Errorf("installedParameters(nil) = %v", got)
	}
}

func TestContentPackDestroyWarning(t *testing.T) {
	ctx := context.Background()
	entity := func(typ, title string, found bool) attr.Value {
		return types.ObjectValueMust(contentPackEntityAttrTypes, map[string]attr.Value{
			"id": types.StringValue("e"), "type": types.StringValue(typ), "title": types.StringValue(title), "found_on_system": types.BoolValue(found),
		})
	}
	state := installationModel(nil, types.StringNull())
	entities := []attr.Value{entity("stream", "s", false), entity("input", "already there", true)}
	for i := 0; i < 11; i++ {
		entities = append(entities, entity("grok_pattern", "p", false))
	}
	state.Entities = types.ListValueMust(types.ObjectType{AttrTypes: contentPackEntityAttrTypes}, entities)
	got := contentPackDestroyWarning(ctx, state)
	for _, want := range []string{"deletes the 12 entities", `stream "s"`, "and 2 more", "uninstall_on_destroy = false"} {
		if !strings.Contains(got, want) {
			t.Errorf("warning %q lacks %q", got, want)
		}
	}
	if strings.Contains(got, "already there") {
		t.Errorf("warning %q names an entity found on the system", got)
	}
	state.Entities = types.ListValueMust(types.ObjectType{AttrTypes: contentPackEntityAttrTypes}, []attr.Value{entity("input", "x", true)})
	if got := contentPackDestroyWarning(ctx, state); got != "" {
		t.Errorf("warning %q, want none when nothing is deleted", got)
	}
}

func TestContentPackInstallationValidateConfig(t *testing.T) {
	ctx := context.Background()
	r := NewContentPackInstallationResource()
	var rs resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &rs)
	v := types.StringValue
	for _, tc := range []struct {
		name       string
		parameters map[string]string
		secrets    map[string]string
		version    types.String
		wantError  string
	}{
		{"parameters only", map[string]string{"a": "1"}, nil, types.StringNull(), ""},
		{"secrets with a version", map[string]string{"a": "1"}, map[string]string{"pw": "s"}, v("1"), ""},
		{"secrets without a version", nil, map[string]string{"pw": "s"}, types.StringNull(), "Missing parameters_wo_version"},
		{"version without secrets", nil, nil, v("1"), "Unused parameters_wo_version"},
		{"parameter in both", map[string]string{"pw": "1"}, map[string]string{"pw": "s"}, v("1"), "Conflicting content pack parameters"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := installationModel(tc.parameters, tc.version)
			model.ParametersWO = stringMap(tc.secrets)
			plan := tfsdk.Plan{Schema: rs.Schema}
			if diags := plan.Set(ctx, model); diags.HasError() {
				t.Fatal(diags)
			}
			resp := &resource.ValidateConfigResponse{}
			r.(resource.ResourceWithValidateConfig).ValidateConfig(ctx, resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: rs.Schema, Raw: plan.Raw}}, resp)
			var got string
			if resp.Diagnostics.HasError() {
				got = resp.Diagnostics.Errors()[0].Summary()
			}
			if got != tc.wantError {
				t.Errorf("error %q, want %q", got, tc.wantError)
			}
		})
	}
}
