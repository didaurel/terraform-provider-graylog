// helpers.go - small helpers shared across resource/data source implementations
package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// ruleTitleFromSourceRegex and pipelineTitleFromSourceRegex extract the
// quoted name Graylog itself derives a graylog_pipeline_rule/graylog_pipeline
// title from (the `rule "NAME"` / `pipeline "NAME"` line at the start of
// source — see those resources' doc comments). Deliberately does NOT handle
// an escaped quote (\") inside the name: GRL rule/pipeline names are plain
// identifiers in every real-world source this provider has seen, and a
// title containing a literal quote is unsupported — deriveTitleFromSource
// still returns a match in that case, just truncated at the first embedded
// `"`, which would differ from Graylog's own title and surface as a clear
// "Provider produced inconsistent result after apply" rather than silently
// wrong state.
var (
	ruleTitleFromSourceRegex     = regexp.MustCompile(`(?s)^\s*rule\s+"([^"]*)"`)
	pipelineTitleFromSourceRegex = regexp.MustCompile(`(?s)^\s*pipeline\s+"([^"]*)"`)
)

// deriveTitleFromSource returns the name re captures at the start of
// source, and whether it matched at all. A non-match (source doesn't start
// with the expected `keyword "NAME"` form, e.g. a leading comment this
// provider doesn't account for) is reported as ok=false rather than
// guessed — callers must leave title alone (Computed/Unknown) rather than
// ever set a value they aren't confident matches what Graylog will derive.
func deriveTitleFromSource(re *regexp.Regexp, source string) (title string, ok bool) {
	m := re.FindStringSubmatch(source)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// stringOrEnv returns v's configured value if set, otherwise the given
// environment variable — the standard Terraform provider convention for
// connection/credential attributes, so acceptance tests (and real usage)
// don't need secrets inlined in HCL.
func stringOrEnv(v types.String, envVar string) string {
	if !v.IsNull() && v.ValueString() != "" {
		return v.ValueString()
	}
	return os.Getenv(envVar)
}

// mapHasUnknownElement reports whether any value in m is unknown, even when
// m itself is known (e.g. headers = { "X-Bypass" = random_password.x.result }
// — the map is known at plan time, but that one element isn't).
func mapHasUnknownElement(m types.Map) bool {
	for _, v := range m.Elements() {
		if v.IsUnknown() {
			return true
		}
	}
	return false
}

// extractStringSet converts a types.Set of strings to []string. A single
// shared implementation — this used to exist as three separate,
// functionally-identical copies (roleResource.extractPermissions,
// setToStringSlice on graylog_user, and one specific to
// graylog_pipeline_connection).
func extractStringSet(ctx context.Context, set types.Set) ([]string, diag.Diagnostics) {
	var diags diag.Diagnostics

	if set.IsNull() || set.IsUnknown() {
		return []string{}, diags
	}

	elements := make([]types.String, 0, len(set.Elements()))
	diags.Append(set.ElementsAs(ctx, &elements, false)...)

	values := make([]string, len(elements))
	for i, elem := range elements {
		values[i] = elem.ValueString()
	}

	return values, diags
}

// extractStringList converts a types.List of strings to []string. Same
// reasoning as extractStringSet, but for attributes where element order is
// meaningful (e.g. graylog_ldap_authentication_backend's email_attributes,
// where Graylog tries each attribute in order).
func extractStringList(ctx context.Context, list types.List) ([]string, diag.Diagnostics) {
	var diags diag.Diagnostics

	if list.IsNull() || list.IsUnknown() {
		return []string{}, diags
	}

	elements := make([]types.String, 0, len(list.Elements()))
	diags.Append(list.ElementsAs(ctx, &elements, false)...)

	values := make([]string, len(elements))
	for i, elem := range elements {
		values[i] = elem.ValueString()
	}

	return values, diags
}

// extractStringMap converts a types.Map of strings to map[string]string
// (e.g. graylog_input's static_fields).
func extractStringMap(ctx context.Context, m types.Map) (map[string]string, diag.Diagnostics) {
	var diags diag.Diagnostics

	if m.IsNull() || m.IsUnknown() {
		return map[string]string{}, diags
	}

	elements := make(map[string]types.String, len(m.Elements()))
	diags.Append(m.ElementsAs(ctx, &elements, false)...)

	values := make(map[string]string, len(elements))
	for k, v := range elements {
		values[k] = v.ValueString()
	}

	return values, diags
}

// decodeJSONObject decodes raw, the value of the JSON string attribute
// attr (e.g. "configuration"), into the map sent to Graylog. JSON null is
// rejected too: json.Unmarshal accepts it without error and leaves the map
// nil, which callers then write into (the "type" key, merged secrets) and
// crash the provider, e.g. with configuration = jsonencode(var.cfg) and
// var.cfg null.
func decodeJSONObject(attr, raw string) (map[string]interface{}, error) {
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil, fmt.Errorf("%s must be a valid JSON object: %w", attr, err)
	}
	if decoded == nil {
		return nil, fmt.Errorf("%s must be a JSON object, not null", attr)
	}
	return decoded, nil
}

// clientFromProviderData extracts the configured *client.GraylogClient from
// providerData, appending a diagnostic error if it's missing or of the
// wrong type. Every resource/data source's Configure method needs exactly
// this check, so it lives here once instead of ~12 near-identical copies.
// kind is "Resource" or "Data Source", matching each caller's previous
// error message text exactly.
func clientFromProviderData(providerData any, kind string) (*client.GraylogClient, diag.Diagnostics) {
	var diags diag.Diagnostics

	if providerData == nil {
		return nil, diags
	}

	c, ok := providerData.(*client.GraylogClient)
	if !ok {
		diags.AddError(
			fmt.Sprintf("Unexpected %s Configure Type", kind),
			fmt.Sprintf("Expected *client.GraylogClient, got: %T", providerData),
		)
		return nil, diags
	}

	return c, diags
}

// normalizeTimestamp truncates a Graylog timestamp to millisecond precision
// and re-formats it with a fixed (non-trimmed) number of fractional digits.
//
// Real bug found via acceptance testing: Graylog returns creation_date with
// nanosecond precision right after CreateIndexSet (e.g.
// "2026-12-09T11:59:17.385405948Z") but only millisecond precision on a
// later GetIndexSet (e.g. "2026-12-09T11:59:17.385Z") — presumably because
// it's stored as a millisecond-precision date internally. Without this,
// every refresh after create would show a spurious diff. Used by every
// resource with a Graylog-computed timestamp (index_set, stream, user_token).
// Falls back to the raw string if it doesn't parse as a timestamp.
func normalizeTimestamp(raw string) string {
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return raw
	}
	return t.Truncate(time.Millisecond).Format("2006-01-02T15:04:05.000Z07:00")
}
