// input_static_fields.go - graylog_input's static_fields.
//
// Graylog has no endpoint to replace an input's static fields at once,
// only one to add (or overwrite) a field and one to delete it (see
// internal/client/inputs.go's AddInputStaticField/DeleteInputStaticField).
// Create adds every configured field; Update sends only the difference.
// Each add or delete restarts the input on Graylog's side, which is why
// Create and Update settle its run state afterwards (input_run_state.go).
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// addStaticFields adds every field of a just-created input.
func (r *inputResource) addStaticFields(ctx context.Context, inputID string, fields map[string]string) diag.Diagnostics {
	var diags diag.Diagnostics
	for key, value := range fields {
		if err := r.client.AddInputStaticField(ctx, inputID, key, value); err != nil {
			diags.AddError(
				"Error adding static field",
				fmt.Sprintf("Input %s was created but static field %q could not be added: %s", inputID, key, err),
			)
			return diags
		}
	}
	return diags
}

// syncStaticFields brings an input's fields from oldFields to newFields:
// it removes keys no longer present, then upserts only keys that are new
// or whose value changed (see staticFieldsDiff).
func (r *inputResource) syncStaticFields(ctx context.Context, inputID string, oldFields, newFields map[string]string) diag.Diagnostics {
	var diags diag.Diagnostics
	toDelete, toUpsert := staticFieldsDiff(oldFields, newFields)
	for _, key := range toDelete {
		if err := r.client.DeleteInputStaticField(ctx, inputID, key); err != nil {
			diags.AddError(
				"Error removing static field",
				fmt.Sprintf("Could not remove static field %q from input %s: %s", key, inputID, err),
			)
			return diags
		}
	}
	for key, value := range toUpsert {
		if err := r.client.AddInputStaticField(ctx, inputID, key, value); err != nil {
			diags.AddError(
				"Error setting static field",
				fmt.Sprintf("Could not set static field %q on input %s: %s", key, inputID, err),
			)
			return diags
		}
	}
	return diags
}

// staticFieldsDiff is the pure part of Update's static_fields sync (no
// bulk-replace endpoint — see that schema attribute's doc comment): which
// keys to delete (present in old, gone from new), and which to upsert (new,
// or present in both but with a different value). A key present in both
// with the SAME value needs no request at all. This used to upsert every
// key in new unconditionally, one unnecessary POST per unchanged key on
// every Update.
func staticFieldsDiff(oldFields, newFields map[string]string) (toDelete []string, toUpsert map[string]string) {
	for key := range oldFields {
		if _, stillPresent := newFields[key]; !stillPresent {
			toDelete = append(toDelete, key)
		}
	}

	toUpsert = make(map[string]string)
	for key, value := range newFields {
		if oldValue, present := oldFields[key]; present && oldValue == value {
			continue
		}
		toUpsert[key] = value
	}
	return toDelete, toUpsert
}
