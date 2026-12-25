package provider

import (
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
)

// fallbackKeys returns a fixed "fallback" func for use in table tests.
func fallbackKeys(keys map[string]bool, ok bool) func() (map[string]bool, bool) {
	return func() (map[string]bool, bool) { return keys, ok }
}

func TestFilterToReference(t *testing.T) {
	tests := []struct {
		name      string
		full      map[string]interface{}
		reference jsontypes.Normalized
		fallback  func() (map[string]bool, bool)
		want      map[string]interface{}
	}{
		{
			name:      "empty reference object keeps nothing",
			full:      map[string]interface{}{"a": "x", "b": nil},
			reference: jsontypes.NewNormalizedValue("{}"),
			fallback:  fallbackKeys(nil, false),
			want:      map[string]interface{}{},
		},
		{
			name:      "reference key explicitly null, response omits it: preserved as null",
			full:      map[string]interface{}{"other": "x"},
			reference: jsontypes.NewNormalizedValue(`{"cron_expression":null}`),
			fallback:  fallbackKeys(nil, false),
			want:      map[string]interface{}{"cron_expression": nil},
		},
		{
			name:      "reference key explicitly null, response also null: preserved as null",
			full:      map[string]interface{}{"cron_expression": nil},
			reference: jsontypes.NewNormalizedValue(`{"cron_expression":null}`),
			fallback:  fallbackKeys(nil, false),
			want:      map[string]interface{}{"cron_expression": nil},
		},
		{
			name:      "response-only null key not in reference: dropped",
			full:      map[string]interface{}{"conditions": nil, "query": ""},
			reference: jsontypes.NewNormalizedValue(`{"query":""}`),
			fallback:  fallbackKeys(nil, false),
			want:      map[string]interface{}{"query": ""},
		},
		{
			name:      "reference key non-null but response null: surfaces as a real diff (key dropped)",
			full:      map[string]interface{}{"conditions": nil},
			reference: jsontypes.NewNormalizedValue(`{"conditions":{"expression":{}}}`),
			fallback:  fallbackKeys(nil, false),
			want:      map[string]interface{}{},
		},
		{
			name:      "reference key non-null and response has it: kept",
			full:      map[string]interface{}{"email_recipients": []interface{}{"a@example.com"}},
			reference: jsontypes.NewNormalizedValue(`{"email_recipients":["a@example.com"]}`),
			fallback:  fallbackKeys(nil, false),
			want:      map[string]interface{}{"email_recipients": []interface{}{"a@example.com"}},
		},
		{
			name:      "null reference (import): falls back to registry, dropping nulls",
			full:      map[string]interface{}{"url": "x", "api_key": nil},
			reference: jsontypes.NewNormalizedNull(),
			fallback:  fallbackKeys(map[string]bool{"url": true, "api_key": true}, true),
			want:      map[string]interface{}{"url": "x"},
		},
		{
			name:      "empty-string reference (import, same as null): falls back to registry",
			full:      map[string]interface{}{"url": "x"},
			reference: jsontypes.NewNormalizedValue(""),
			fallback:  fallbackKeys(map[string]bool{"url": true}, true),
			want:      map[string]interface{}{"url": "x"},
		},
		{
			name:      "null reference, unregistered type: full passthrough",
			full:      map[string]interface{}{"a": "x", "b": nil},
			reference: jsontypes.NewNormalizedNull(),
			fallback:  fallbackKeys(nil, false),
			want:      map[string]interface{}{"a": "x", "b": nil},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := filterToReference(tt.full, tt.reference, tt.fallback)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

// TestFilterToReferenceNested covers the recursion into nested objects
// and same-length arrays (see filterMapToReference).
func TestFilterToReferenceNested(t *testing.T) {
	noFallback := fallbackKeys(nil, false)
	tests := []struct {
		name      string
		full      map[string]interface{}
		reference string
		want      map[string]interface{}
	}{
		{
			name: "padding inside array elements dropped",
			full: map[string]interface{}{"series": []interface{}{
				map[string]interface{}{"type": "count", "id": "c1", "field": nil},
				map[string]interface{}{"type": "avg", "id": "a1", "field": "f", "whole_number": false},
			}},
			reference: `{"series":[{"type":"count","id":"c1"},{"type":"avg","id":"a1","field":"f"}]}`,
			want: map[string]interface{}{"series": []interface{}{
				map[string]interface{}{"type": "count", "id": "c1"},
				map[string]interface{}{"type": "avg", "id": "a1", "field": "f"},
			}},
		},
		{
			name: "nested object: padding dropped, explicit null kept",
			full: map[string]interface{}{"conditions": map[string]interface{}{
				"expression": map[string]interface{}{"expr": ">", "extra": 1.0},
			}},
			reference: `{"conditions":{"expression":{"expr":">","note":null}}}`,
			want: map[string]interface{}{"conditions": map[string]interface{}{
				"expression": map[string]interface{}{"expr": ">", "note": nil},
			}},
		},
		{
			name:      "arrays of different lengths returned as is (real diff)",
			full:      map[string]interface{}{"series": []interface{}{map[string]interface{}{"id": "a", "pad": nil}, map[string]interface{}{"id": "b"}}},
			reference: `{"series":[{"id":"a"}]}`,
			want:      map[string]interface{}{"series": []interface{}{map[string]interface{}{"id": "a", "pad": nil}, map[string]interface{}{"id": "b"}}},
		},
		{
			name:      "type mismatch returned as is (real diff)",
			full:      map[string]interface{}{"x": "scalar"},
			reference: `{"x":{"a":1}}`,
			want:      map[string]interface{}{"x": "scalar"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := filterToReference(tt.full, jsontypes.NewNormalizedValue(tt.reference), noFallback)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestSecretsToBeCleared(t *testing.T) {
	tests := []struct {
		name          string
		previouslySet []string
		provided      map[string]bool
		want          []string
	}{
		{
			name:          "nothing previously set",
			previouslySet: nil,
			provided:      map[string]bool{"basic_auth": true},
			want:          nil,
		},
		{
			name:          "everything provided again",
			previouslySet: []string{"basic_auth"},
			provided:      map[string]bool{"basic_auth": true},
			want:          nil,
		},
		{
			name:          "one key missing from secret_configuration",
			previouslySet: []string{"basic_auth", "api_secret"},
			provided:      map[string]bool{"basic_auth": true},
			want:          []string{"api_secret"},
		},
		{
			name:          "secret_configuration empty or unset",
			previouslySet: []string{"basic_auth"},
			provided:      map[string]bool{},
			want:          []string{"basic_auth"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := secretsToBeCleared(tt.previouslySet, tt.provided)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}
