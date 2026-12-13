// config_filter.go - shared filtering logic for the polymorphic
// "config" JSON attribute on graylog_event_definition and
// graylog_event_notification.
//
// Graylog pads a minimal config back with extra keys at server-side
// defaults (confirmed empirically for both aggregation-v1 and
// email-notification-v1 — see client.EventDefinitionConfigKeys' and
// client.NotificationConfigKeys' doc comments). Mapping every echoed
// key verbatim into state would create a permanent diff against a
// user's intentionally minimal config, so Read/Create/Update filter
// the response down to whatever keys the caller's own reference
// (the plan on Create/Update, the prior state on a plain Read)
// actually has — not a fixed, restrictive allowlist: see
// event_definition_resource.go's top comment for why an allowlist was
// tried first and abandoned (it blocked real fields this provider's
// own tests never exercised, and still produced a false diff for an
// explicitly-set default value like use_cron_scheduling=false). The
// static per-type registry only matters as a fallback when there's no
// reference to read from at all — `terraform import`'s first Read,
// before any state exists.
package provider

import (
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
)

// referenceConfig decodes model into a map, and reports whether
// decoding succeeded at all. It fails (ok=false) when there's nothing
// to decode — model is null/unknown/empty, which is exactly
// `terraform import`'s first Read, before any prior config/state
// exists to reference.
func referenceConfig(model jsontypes.Normalized) (map[string]interface{}, bool) {
	if model.IsNull() || model.IsUnknown() || model.ValueString() == "" {
		return nil, false
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(model.ValueString()), &decoded); err != nil {
		return nil, false
	}
	return decoded, true
}

// filterToReference filters full (an API response's config map) down
// to the keys that belong in state. It prefers reference (see
// referenceConfig) when there is one; fallback (the static per-type
// registry) only applies when there isn't — see this file's top
// comment for why.
//
// Null handling is the subtle part, confirmed empirically, 2026-12-13:
// a key missing from full, or present as JSON null, is USUALLY
// Graylog's own padding default (e.g. "conditions" when "series" is
// empty, or "cron_expression" when "use_cron_scheduling" is false) —
// but not always. A user writing `cron_expression = var.use_cron ?
// "..." : null` (an ordinary conditional-value pattern) produces a
// config where that key is explicitly null, and Graylog's response
// for that is indistinguishable from "never mentioned at all". Only
// the REFERENCE's own null-ness can tell the two apart: if the
// reference has the key explicitly set to null, this function keeps
// it as null in state too (reproducing the user's own config exactly,
// so there's no diff); if the reference doesn't mention the key at
// all, it's dropped (avoiding the padding problem this function
// exists to solve in the first place). A key that IS null-in-reference
// but non-null in the response, or non-null-in-reference but null in
// the response (e.g. the "conditions" case above, if the user did set
// it), is intentionally left to surface as a real diff — that means
// Graylog didn't actually apply what the user asked for, which is
// worth seeing, not masking.
//
// The fallback path (no reference at all) has no such user intent to
// preserve, so it only keeps non-null values — same reasoning as
// before this function existed.
func filterToReference(full map[string]interface{}, reference jsontypes.Normalized, fallback func() (map[string]bool, bool)) map[string]interface{} {
	if ref, ok := referenceConfig(reference); ok {
		filtered := make(map[string]interface{}, len(ref))
		for k, refV := range ref {
			v, present := full[k]
			switch {
			case present && v != nil:
				filtered[k] = v
			case refV == nil:
				filtered[k] = nil
			}
		}
		return filtered
	}

	keys, ok := fallback()
	if !ok {
		return full
	}
	filtered := make(map[string]interface{}, len(keys))
	for k := range keys {
		if v, ok := full[k]; ok && v != nil {
			filtered[k] = v
		}
	}
	return filtered
}
