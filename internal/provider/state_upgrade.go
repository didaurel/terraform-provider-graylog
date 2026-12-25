// state_upgrade.go - schema version upgrades for resources whose attributes
// were renamed (or, later, transformed) between provider versions.
//
// The upgraders work on the raw JSON state rather than a typed PriorSchema:
// they only rename or rewrite a few top-level keys, so redeclaring each
// resource's whole v0 schema would be a lot of code for nothing. The result
// is decoded with the CURRENT schema, so a key the upgrader forgot to
// rename fails loudly ("unsupported attribute") instead of being dropped,
// and an attribute added since is simply null until the next Read.
package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// rawState is a resource state as stored by Terraform: top-level attribute
// name -> JSON value.
type rawState map[string]json.RawMessage

// rawStateUpgrader returns a StateUpgrader that applies transform to the
// raw JSON state, then re-encodes it with r's current schema.
func rawStateUpgrader(r resource.Resource, transform func(rawState) error) resource.StateUpgrader {
	return resource.StateUpgrader{
		StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
			if req.RawState == nil || req.RawState.JSON == nil {
				resp.Diagnostics.AddError("Unable to upgrade state", "The prior state has no JSON representation.")
				return
			}
			var state rawState
			if err := json.Unmarshal(req.RawState.JSON, &state); err != nil {
				resp.Diagnostics.AddError("Unable to upgrade state", fmt.Sprintf("Could not decode the prior state: %s", err))
				return
			}
			if err := transform(state); err != nil {
				resp.Diagnostics.AddError("Unable to upgrade state", err.Error())
				return
			}
			upgraded, err := json.Marshal(state)
			if err != nil {
				resp.Diagnostics.AddError("Unable to upgrade state", fmt.Sprintf("Could not encode the upgraded state: %s", err))
				return
			}

			var schemaResp resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
			resp.Diagnostics.Append(schemaResp.Diagnostics...)
			if resp.Diagnostics.HasError() {
				return
			}
			typ := schemaResp.Schema.Type().TerraformType(ctx)
			val, err := tftypes.ValueFromJSONWithOpts(upgraded, typ, tftypes.ValueFromJSONOpts{})
			if err != nil {
				resp.Diagnostics.AddError("Unable to upgrade state", fmt.Sprintf("The upgraded state does not match the current schema: %s", err))
				return
			}
			dv, err := tfprotov6.NewDynamicValue(typ, val)
			if err != nil {
				resp.Diagnostics.AddError("Unable to upgrade state", fmt.Sprintf("Could not encode the upgraded state: %s", err))
				return
			}
			resp.DynamicValue = &dv
		},
	}
}

// renameAttributes returns a transform renaming top-level attributes
// (old name -> new name). A missing old key is fine (nothing to rename); an
// already present new key is an error rather than silently overwritten.
func renameAttributes(renames map[string]string) func(rawState) error {
	return func(state rawState) error {
		for oldName, newName := range renames {
			v, ok := state[oldName]
			if !ok {
				continue
			}
			if _, exists := state[newName]; exists {
				return fmt.Errorf("prior state has both %q and %q", oldName, newName)
			}
			state[newName] = v
			delete(state, oldName)
		}
		return nil
	}
}

// v0ConfigRenames are the 0.1.x -> 0.2.0 renames of the JSON configuration
// attributes, shared by the resources that had them.
var (
	v0ConfigRename = map[string]string{
		"config": "configuration",
	}
	v0SecretConfigRenames = map[string]string{
		"config":                "configuration",
		"secret_config":         "secret_configuration",
		"secret_config_version": "secret_configuration_version",
	}
)
