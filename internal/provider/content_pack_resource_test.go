package provider

import (
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

func TestContentPackIdentity(t *testing.T) {
	_, id, rev, name, err := contentPackIdentity(`{"v":"1","id":"p1","rev":3,"name":"Pack"}`)
	if err != nil || id != "p1" || rev != 3 || name != "Pack" {
		t.Errorf("identity = (%q, %d, %q, %v)", id, rev, name, err)
	}
	for content, want := range map[string]string{
		`[]`:                           "valid JSON object",
		`{"v":"2","id":"p","rev":1}`:   "version 1",
		`{"v":"1","rev":1}`:            `non-empty string "id"`,
		`{"v":"1","id":" ","rev":1}`:   `non-empty string "id"`,
		`{"v":"1","id":"p"}`:           `integer "rev"`,
		`{"v":"1","id":"p","rev":0}`:   `integer "rev"`,
		`{"v":"1","id":"p","rev":1.5}`: `integer "rev"`,
	} {
		if _, _, _, _, err := contentPackIdentity(content); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want it to mention %q", content, err, want)
		}
	}
}

func TestContentPackParameters(t *testing.T) {
	pack := map[string]any{"parameters": []any{
		map[string]any{"name": "port", "type": "integer", "default_value": float64(5044)},
		map[string]any{"name": "host", "type": "string"},
		map[string]any{"name": "tls", "type": "boolean", "default_value": nil},
		map[string]any{"name": "ratio", "type": "double", "default_value": 0.5},
	}}
	got, err := contentPackParameters(pack, map[string]string{"host": "h", "tls": "true"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]client.ValueReference{
		"port":  {Type: "integer", Value: float64(5044)},
		"host":  {Type: "string", Value: "h"},
		"tls":   {Type: "boolean", Value: true},
		"ratio": {Type: "double", Value: 0.5},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parameters = %v, want %v", got, want)
	}
	if got, err := contentPackParameters(pack, map[string]string{"host": "h", "tls": "false", "port": "9000", "ratio": "2"}); err != nil ||
		got["port"].Value != int64(9000) || got["ratio"].Value != float64(2) {
		t.Errorf("converted = (%v, %v)", got, err)
	}
	for _, tc := range []struct {
		values map[string]string
		want   string
	}{
		{map[string]string{"tls": "true"}, "without a default must be set: host"},
		{map[string]string{"host": "h"}, "without a default must be set: tls"},
		{map[string]string{"host": "h", "tls": "true", "nope": "x"}, "declares no parameter nope (declared: host, port, ratio, tls)"},
		{map[string]string{"host": "h", "tls": "yes please"}, `parameter "tls": "yes please" is not true or false`},
		{map[string]string{"host": "h", "tls": "true", "port": "80.5"}, `parameter "port": "80.5" is not an integer`},
	} {
		if _, err := contentPackParameters(pack, tc.values); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: err = %v, want it to contain %q", tc.values, err, tc.want)
		}
	}
	if _, err := contentPackParameters(map[string]any{}, map[string]string{"x": "1"}); err == nil || !strings.Contains(err.Error(), "(declared: none)") {
		t.Errorf("no declared parameters: err = %v", err)
	}
}

func TestParameterString(t *testing.T) {
	for v, want := range map[client.ValueReference]string{
		{Type: "string", Value: "x"}:          "x",
		{Type: "integer", Value: float64(42)}: "42",
		{Type: "long", Value: float64(1e10)}:  "10000000000",
		{Type: "double", Value: 0.25}:         "0.25",
		{Type: "boolean", Value: false}:       "false",
	} {
		if got := parameterString(v); got != want {
			t.Errorf("parameterString(%v) = %q, want %q", v, got, want)
		}
	}
}

func TestSameParameterValues(t *testing.T) {
	pack := map[string]any{"parameters": []any{
		map[string]any{"name": "port", "type": "integer", "default_value": float64(5044)},
		map[string]any{"name": "host", "type": "string"},
		map[string]any{"name": "ratio", "type": "double", "default_value": 0.5},
	}}
	imported := map[string]string{"port": "5044", "host": "h", "ratio": "0.5"}
	for _, tc := range []struct {
		name string
		a, b map[string]string
		want bool
	}{
		{"defaults left out", imported, map[string]string{"host": "h"}, true},
		{"default written out", map[string]string{"host": "h"}, map[string]string{"host": "h", "port": "5044"}, true},
		{"same number, other spelling", map[string]string{"host": "h", "ratio": "0.5"}, map[string]string{"host": "h", "ratio": "0.50"}, true},
		{"other value", imported, map[string]string{"host": "h", "port": "5045"}, false},
		{"default left out, value differed", map[string]string{"host": "h", "port": "1"}, map[string]string{"host": "h"}, false},
		{"parameter without a default changed", map[string]string{"host": "h"}, map[string]string{"host": "g"}, false},
		{"parameter without a default left out", map[string]string{"host": "h"}, map[string]string{}, false},
		{"unknown parameter", map[string]string{"host": "h"}, map[string]string{"host": "h", "other": "1"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameParameterValues(pack, tc.a, tc.b); got != tc.want {
				t.Errorf("sameParameterValues(%v, %v) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestKnownParameters(t *testing.T) {
	m := types.MapValueMust(types.StringType, map[string]attr.Value{"a": types.StringValue("1")})
	if got, ok := knownParameters(m); !ok || got["a"] != "1" || len(got) != 1 {
		t.Errorf("knownParameters(known) = %v, %v", got, ok)
	}
	if got, ok := knownParameters(types.MapNull(types.StringType)); !ok || len(got) != 0 {
		t.Errorf("knownParameters(null) = %v, %v, want empty, true", got, ok)
	}
	if _, ok := knownParameters(types.MapUnknown(types.StringType)); ok {
		t.Error("knownParameters(unknown) is known")
	}
	partial := types.MapValueMust(types.StringType, map[string]attr.Value{"a": types.StringUnknown()})
	if _, ok := knownParameters(partial); ok {
		t.Error("knownParameters(unknown element) is known")
	}
}
