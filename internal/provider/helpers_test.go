package provider

import (
	"context"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

func TestMapHasUnknownElement(t *testing.T) {
	tests := []struct {
		name string
		m    types.Map
		want bool
	}{
		{
			name: "null map",
			m:    types.MapNull(types.StringType),
			want: false,
		},
		{
			name: "known map, no unknown elements",
			m: types.MapValueMust(types.StringType, map[string]attr.Value{
				"X-Bypass": types.StringValue("secret"),
			}),
			want: false,
		},
		{
			name: "known map with one unknown element",
			m: types.MapValueMust(types.StringType, map[string]attr.Value{
				"X-Bypass": types.StringUnknown(),
			}),
			want: true,
		},
		{
			// The map itself being Unknown is handled by the separate
			// config.Headers.IsUnknown() check in Configure — this case
			// makes that division of responsibility explicit instead of
			// leaving it an unstated assumption.
			name: "fully unknown map",
			m:    types.MapUnknown(types.StringType),
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mapHasUnknownElement(tt.m); got != tt.want {
				t.Errorf("mapHasUnknownElement() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDeriveTitleFromSource(t *testing.T) {
	tests := []struct {
		name      string
		re        *regexp.Regexp
		source    string
		wantTitle string
		wantOK    bool
	}{
		{
			name:      "rule, minimal",
			re:        ruleTitleFromSourceRegex,
			source:    "rule \"my_rule\"\nwhen\n  true\nthen\nend",
			wantTitle: "my_rule",
			wantOK:    true,
		},
		{
			name:      "pipeline, minimal",
			re:        pipelineTitleFromSourceRegex,
			source:    "pipeline \"my_pipeline\"\nstage 0 match either\nend",
			wantTitle: "my_pipeline",
			wantOK:    true,
		},
		{
			// A heredoc's first line is often blank (<<-EOT on its own
			// line) — the regex must tolerate leading whitespace/newlines,
			// matching what every example .tf in this repo actually does.
			name:      "rule, leading blank line and indentation",
			re:        ruleTitleFromSourceRegex,
			source:    "\n  rule \"my_rule\"\nwhen\n  true\nthen\nend",
			wantTitle: "my_rule",
			wantOK:    true,
		},
		{
			name:   "wrong keyword for this regex",
			re:     ruleTitleFromSourceRegex,
			source: "pipeline \"my_pipeline\"\nstage 0 match either\nend",
			wantOK: false,
		},
		{
			name:   "no quoted name at all",
			re:     ruleTitleFromSourceRegex,
			source: "rule my_rule\nwhen\n  true\nthen\nend",
			wantOK: false,
		},
		{
			name:   "a comment before the keyword isn't matched",
			re:     ruleTitleFromSourceRegex,
			source: "// a comment\nrule \"my_rule\"\nwhen\n  true\nthen\nend",
			wantOK: false,
		},
		{
			// Documents the known, accepted limitation from
			// deriveTitleFromSource's doc comment: an escaped quote isn't
			// understood, so the derived name is truncated at the first
			// literal `"`. This is deliberately still ok=true (not a
			// non-match) — the caller sets a title that then won't match
			// Graylog's own (unescaped) title, which is surfaced as a
			// clear apply-time error rather than silently wrong state.
			name:      "embedded quote truncates the match (known limitation)",
			re:        ruleTitleFromSourceRegex,
			source:    `rule "a\"b"` + "\nwhen\n  true\nthen\nend",
			wantTitle: `a\`,
			wantOK:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotTitle, gotOK := deriveTitleFromSource(tt.re, tt.source)
			if gotOK != tt.wantOK {
				t.Fatalf("deriveTitleFromSource() ok = %v, want %v", gotOK, tt.wantOK)
			}
			if gotOK && gotTitle != tt.wantTitle {
				t.Errorf("deriveTitleFromSource() title = %q, want %q", gotTitle, tt.wantTitle)
			}
		})
	}
}

func TestExtractStringSet(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name      string
		set       types.Set
		want      []string
		wantError bool
	}{
		{name: "null", set: types.SetNull(types.StringType), want: []string{}},
		{name: "unknown", set: types.SetUnknown(types.StringType), want: []string{}},
		{name: "empty", set: types.SetValueMust(types.StringType, []attr.Value{}), want: []string{}},
		{
			name: "values",
			set: types.SetValueMust(types.StringType, []attr.Value{
				types.StringValue("b"), types.StringValue("a"),
			}),
			want: []string{"a", "b"},
		},
		{
			// A set of another element type can't be decoded into
			// strings: reported as a diagnostic, not a panic.
			name:      "wrong element type",
			set:       types.SetValueMust(types.Int64Type, []attr.Value{types.Int64Value(1)}),
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, diags := extractStringSet(ctx, tt.set)
			if diags.HasError() != tt.wantError {
				t.Fatalf("extractStringSet() diags = %v, want error = %v", diags, tt.wantError)
			}
			if tt.wantError {
				return
			}
			sort.Strings(got)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("extractStringSet() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestExtractStringList(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name      string
		list      types.List
		want      []string
		wantError bool
	}{
		{name: "null", list: types.ListNull(types.StringType), want: []string{}},
		{name: "unknown", list: types.ListUnknown(types.StringType), want: []string{}},
		{
			// Order is meaningful for lists (e.g. email_attributes) and
			// must be kept as is.
			name: "values keep their order",
			list: types.ListValueMust(types.StringType, []attr.Value{
				types.StringValue("mail"), types.StringValue("userPrincipalName"),
			}),
			want: []string{"mail", "userPrincipalName"},
		},
		{
			name:      "wrong element type",
			list:      types.ListValueMust(types.BoolType, []attr.Value{types.BoolValue(true)}),
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, diags := extractStringList(ctx, tt.list)
			if diags.HasError() != tt.wantError {
				t.Fatalf("extractStringList() diags = %v, want error = %v", diags, tt.wantError)
			}
			if !tt.wantError && !reflect.DeepEqual(got, tt.want) {
				t.Errorf("extractStringList() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestExtractStringMap(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name      string
		m         types.Map
		want      map[string]string
		wantError bool
	}{
		{name: "null", m: types.MapNull(types.StringType), want: map[string]string{}},
		{name: "unknown", m: types.MapUnknown(types.StringType), want: map[string]string{}},
		{
			name: "values",
			m: types.MapValueMust(types.StringType, map[string]attr.Value{
				"env": types.StringValue("prod"), "team": types.StringValue(""),
			}),
			want: map[string]string{"env": "prod", "team": ""},
		},
		{
			name:      "wrong element type",
			m:         types.MapValueMust(types.Int64Type, map[string]attr.Value{"n": types.Int64Value(1)}),
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, diags := extractStringMap(ctx, tt.m)
			if diags.HasError() != tt.wantError {
				t.Fatalf("extractStringMap() diags = %v, want error = %v", diags, tt.wantError)
			}
			if !tt.wantError && !reflect.DeepEqual(got, tt.want) {
				t.Errorf("extractStringMap() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestClientFromProviderData(t *testing.T) {
	t.Run("nil provider data", func(t *testing.T) {
		// Configure is called before the provider itself is configured
		// (e.g. during validate): no client, and no error either.
		c, diags := clientFromProviderData(nil, "Resource")
		if c != nil || diags.HasError() {
			t.Fatalf("got client %v, diags %v; want nil, no error", c, diags)
		}
	})

	t.Run("graylog client", func(t *testing.T) {
		want := &client.GraylogClient{}
		c, diags := clientFromProviderData(want, "Resource")
		if diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if c != want {
			t.Errorf("got client %p, want %p", c, want)
		}
	})

	t.Run("wrong type", func(t *testing.T) {
		c, diags := clientFromProviderData("not a client", "Data Source")
		if c != nil {
			t.Errorf("got client %v, want nil", c)
		}
		if !diags.HasError() {
			t.Fatal("expected an error diagnostic")
		}
		if got, want := diags[0].Summary(), "Unexpected Data Source Configure Type"; got != want {
			t.Errorf("summary = %q, want %q", got, want)
		}
		if got, want := diags[0].Detail(), "Expected *client.GraylogClient, got: string"; got != want {
			t.Errorf("detail = %q, want %q", got, want)
		}
	})
}

func TestNormalizeTimestamp(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			// The case that motivated normalizeTimestamp: Graylog's create
			// response carries nanoseconds, a later GET only milliseconds.
			name: "nanoseconds truncated to milliseconds",
			raw:  "2026-12-09T11:59:17.385405948Z",
			want: "2026-12-09T11:59:17.385Z",
		},
		{name: "milliseconds unchanged", raw: "2026-12-09T11:59:17.385Z", want: "2026-12-09T11:59:17.385Z"},
		{
			// Truncated, not rounded: rounding .9999 up would move the
			// timestamp to the next second.
			name: "truncated, not rounded",
			raw:  "2026-12-09T11:59:17.9999Z",
			want: "2026-12-09T11:59:17.999Z",
		},
		{name: "no fraction gets three zero digits", raw: "2026-12-09T11:59:17Z", want: "2026-12-09T11:59:17.000Z"},
		{name: "trailing zeros kept", raw: "2026-12-09T11:59:17.100Z", want: "2026-12-09T11:59:17.100Z"},
		{name: "offset kept", raw: "2026-12-09T12:59:17.385+01:00", want: "2026-12-09T12:59:17.385+01:00"},
		{name: "unparseable returned as is", raw: "yesterday", want: "yesterday"},
		{name: "empty returned as is", raw: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeTimestamp(tt.raw); got != tt.want {
				t.Errorf("normalizeTimestamp(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

func TestDecodeJSONObject(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    map[string]interface{}
		wantErr string
	}{
		{name: "object", raw: `{"port":5044,"bind_address":"0.0.0.0"}`, want: map[string]interface{}{"port": float64(5044), "bind_address": "0.0.0.0"}},
		{name: "empty object", raw: `{}`, want: map[string]interface{}{}},
		{
			// json.Unmarshal accepts null into a map without error and
			// leaves it nil: callers would then write into a nil map.
			name:    "null",
			raw:     `null`,
			wantErr: "configuration must be a JSON object, not null",
		},
		{name: "array", raw: `[1]`, wantErr: "configuration must be a valid JSON object: "},
		{name: "string", raw: `"x"`, wantErr: "configuration must be a valid JSON object: "},
		{name: "invalid JSON", raw: `{`, wantErr: "configuration must be a valid JSON object: "},
		{name: "empty string", raw: ``, wantErr: "configuration must be a valid JSON object: "},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeJSONObject("configuration", tt.raw)
			if tt.wantErr != "" {
				if err == nil || !strings.HasPrefix(err.Error(), tt.wantErr) {
					t.Fatalf("decodeJSONObject(%q) error = %v, want prefix %q", tt.raw, err, tt.wantErr)
				}
				if got != nil {
					t.Errorf("decodeJSONObject(%q) = %#v, want nil on error", tt.raw, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("decodeJSONObject(%q) unexpected error: %s", tt.raw, err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("decodeJSONObject(%q) = %#v, want %#v", tt.raw, got, tt.want)
			}
		})
	}
}
