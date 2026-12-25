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
// (old name -> new name), values unchanged.
func renameAttributes(renames map[string]string) func(rawState) error {
	transforms := make([]func(rawState) error, 0, len(renames))
	for oldName, newName := range renames {
		transforms = append(transforms, convertAttribute(oldName, newName, nil))
	}
	return chain(transforms...)
}

// convertAttribute returns a transform renaming oldName to newName and,
// if conv is non-nil, converting its value. A missing old key is fine
// (nothing to convert); an already present new key is an error rather
// than silently overwritten. A JSON null is kept as null, without calling
// conv.
func convertAttribute(oldName, newName string, conv func(json.RawMessage) (json.RawMessage, error)) func(rawState) error {
	return func(state rawState) error {
		v, ok := state[oldName]
		if !ok {
			return nil
		}
		if _, exists := state[newName]; exists && newName != oldName {
			return fmt.Errorf("prior state has both %q and %q", oldName, newName)
		}
		if conv != nil && string(v) != "null" {
			converted, err := conv(v)
			if err != nil {
				return fmt.Errorf("attribute %q: %w", oldName, err)
			}
			v = converted
		}
		delete(state, oldName)
		state[newName] = v
		return nil
	}
}

// chain applies transforms in order, stopping at the first error.
func chain(transforms ...func(rawState) error) func(rawState) error {
	return func(state rawState) error {
		for _, t := range transforms {
			if err := t(state); err != nil {
				return err
			}
		}
		return nil
	}
}

// invertBool converts a JSON boolean to its negation (disabled -> enabled).
func invertBool(v json.RawMessage) (json.RawMessage, error) {
	var b bool
	if err := json.Unmarshal(v, &b); err != nil {
		return nil, fmt.Errorf("expected a boolean, got %s", v)
	}
	return json.Marshal(!b)
}

// enabledFromState converts graylog_event_definition's 0.1.x "state"
// ("ENABLED"/"DISABLED") to the 0.2.0 "enabled" boolean.
func enabledFromState(v json.RawMessage) (json.RawMessage, error) {
	var s string
	if err := json.Unmarshal(v, &s); err != nil {
		return nil, fmt.Errorf("expected a string, got %s", v)
	}
	switch s {
	case "ENABLED":
		return json.RawMessage("true"), nil
	case "DISABLED":
		return json.RawMessage("false"), nil
	}
	return nil, fmt.Errorf("expected \"ENABLED\" or \"DISABLED\", got %q", s)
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
