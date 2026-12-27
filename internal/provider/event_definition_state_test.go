package provider

import (
	"strings"
	"testing"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

func TestEventDefinitionEnabled(t *testing.T) {
	tests := []struct {
		state   string
		enabled bool
		warns   bool
	}{
		{"ENABLED", true, false},
		{"DISABLED", false, false},
		{"PAUSED", false, true},
		{"", false, true},
		{"enabled", false, true}, // case-sensitive, like Graylog
	}
	for _, tt := range tests {
		t.Run(tt.state, func(t *testing.T) {
			got, diags := eventDefinitionEnabled(&client.EventDefinition{ID: "d1", Title: "T", State: tt.state})
			if got.ValueBool() != tt.enabled {
				t.Errorf("enabled = %v, want %v", got.ValueBool(), tt.enabled)
			}
			if diags.HasError() {
				t.Fatalf("unexpected error: %v", diags)
			}
			if warns := diags.WarningsCount() > 0; warns != tt.warns {
				t.Fatalf("warning = %v, want %v", warns, tt.warns)
			}
			if tt.warns && !strings.Contains(diags.Warnings()[0].Detail(), `"`+tt.state+`"`) {
				t.Errorf("warning doesn't name the state: %s", diags.Warnings()[0].Detail())
			}
		})
	}
}
