package provider

import (
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
)

func TestMergeSecret(t *testing.T) {
	tests := []struct {
		name    string
		secret  jsontypes.Normalized
		want    map[string]interface{}
		wantErr bool
	}{
		{"null", jsontypes.NewNormalizedNull(), map[string]interface{}{"a": "1"}, false},
		{"empty string", jsontypes.NewNormalizedValue(""), map[string]interface{}{"a": "1"}, false},
		{"adds and overrides", jsontypes.NewNormalizedValue(`{"a":"s","b":"t"}`), map[string]interface{}{"a": "s", "b": "t"}, false},
		{"invalid JSON", jsontypes.NewNormalizedValue("nope"), nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := map[string]interface{}{"a": "1"}
			err := mergeSecret(target, tt.secret, "secret_configuration")
			if tt.wantErr {
				if err == nil || !strings.HasPrefix(err.Error(), "secret_configuration must be a valid JSON object") {
					t.Fatalf("err = %v, want the attribute-named decode error", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(target, tt.want) {
				t.Errorf("target = %v, want %v", target, tt.want)
			}
		})
	}
}

func TestProvidedSecretKeys(t *testing.T) {
	tests := []struct {
		name   string
		secret jsontypes.Normalized
		want   map[string]bool
	}{
		{"null", jsontypes.NewNormalizedNull(), nil},
		{"unknown", jsontypes.NewNormalizedUnknown(), nil},
		{"invalid JSON", jsontypes.NewNormalizedValue("nope"), nil},
		{"keys", jsontypes.NewNormalizedValue(`{"x":1,"y":{"z":2}}`), map[string]bool{"x": true, "y": true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := providedSecretKeys(tt.secret); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("providedSecretKeys() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDuplicateSecretKeys(t *testing.T) {
	public := map[string]interface{}{"host": "h", "password": "p", "key": "k"}
	got := duplicateSecretKeys(public, map[string]bool{"password": true, "key": true, "other": true})
	if want := []string{"key", "password"}; !reflect.DeepEqual(got, want) {
		t.Errorf("duplicateSecretKeys() = %v, want %v (sorted)", got, want)
	}
	if got := duplicateSecretKeys(public, nil); got != nil {
		t.Errorf("duplicateSecretKeys(nil secret) = %v, want nil", got)
	}
}
