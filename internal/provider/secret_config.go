// secret_config.go - helpers shared by the resources that take a write-only
// secret JSON object next to their public one (graylog_input,
// graylog_output, graylog_event_notification, graylog_lookup_data_adapter):
// merge the secret into the request, find keys set in both attributes,
// build secret_keys_set, and compute the keys an update would clear.
//
// Each resource keeps its own diagnostics (severity and wording differ for
// documented reasons) and decides itself when to merge: see each resource's
// Create/Update.
package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// isKnownJSON reports whether v holds an actual JSON value to decode.
func isKnownJSON(v jsontypes.Normalized) bool {
	return !v.IsNull() && !v.IsUnknown() && v.ValueString() != ""
}

// mergeSecret decodes secret (if set) and merges its keys into target, so
// its values are actually sent to Graylog instead of being silently
// dropped. A secret key overrides the same key in target. attr names the
// attribute in the error message.
func mergeSecret(target map[string]interface{}, secret jsontypes.Normalized, attr string) error {
	if secret.IsNull() || secret.ValueString() == "" {
		return nil
	}

	var secretValues map[string]interface{}
	if err := json.Unmarshal([]byte(secret.ValueString()), &secretValues); err != nil {
		return fmt.Errorf("%s must be a valid JSON object: %w", attr, err)
	}
	for k, v := range secretValues {
		target[k] = v
	}
	return nil
}

// providedSecretKeys decodes secret's keys into a set — nil (not an error)
// when secret isn't known and set, or fails to decode, since every caller
// treats "nothing provided" and "couldn't be decoded" the same way
// (Create/Update themselves already surface a decode error).
func providedSecretKeys(secret jsontypes.Normalized) map[string]bool {
	if !isKnownJSON(secret) {
		return nil
	}
	var values map[string]interface{}
	if err := json.Unmarshal([]byte(secret.ValueString()), &values); err != nil {
		return nil
	}
	keys := make(map[string]bool, len(values))
	for k := range values {
		keys[k] = true
	}
	return keys
}

// duplicateSecretKeys returns, sorted, the keys of secret also present in
// public: the "key set in both" check of each resource's ModifyPlan.
func duplicateSecretKeys(public map[string]interface{}, secret map[string]bool) []string {
	var dups []string
	for k := range secret {
		if _, ok := public[k]; ok {
			dups = append(dups, k)
		}
	}
	sort.Strings(dups)
	return dups
}

// secretConfigKeysSet converts secret's keys into the types.Set
// secret_keys_set stores — an empty set (not null) when secret isn't set,
// so the attribute's schema contract ("Computed", never null) holds.
func secretConfigKeysSet(ctx context.Context, secret jsontypes.Normalized) (types.Set, diag.Diagnostics) {
	provided := providedSecretKeys(secret)
	keys := make([]string, 0, len(provided))
	for k := range provided {
		keys = append(keys, k)
	}
	return types.SetValueFrom(ctx, types.StringType, keys)
}

// secretsToBeCleared returns, sorted, the keys in previouslySet that
// aren't in provided — the pure part of ModifyPlan's clearing warning,
// pulled out so it can be unit-tested without needing a real plan/state
// (same reasoning as config_filter.go's filterToReference).
func secretsToBeCleared(previouslySet []string, provided map[string]bool) []string {
	var cleared []string
	for _, k := range previouslySet {
		if !provided[k] {
			cleared = append(cleared, k)
		}
	}
	sort.Strings(cleared)
	return cleared
}
