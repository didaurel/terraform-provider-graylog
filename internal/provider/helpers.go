// helpers.go - small helpers shared across resource/data source implementations
package provider

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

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
// graylog_pipeline_connection), flagged as duplication by audit n°23.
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
