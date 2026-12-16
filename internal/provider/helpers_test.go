package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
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
