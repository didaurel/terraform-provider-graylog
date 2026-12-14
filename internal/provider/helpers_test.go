package provider

import (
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
