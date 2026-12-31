package provider

import (
	"reflect"
	"strings"
	"testing"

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
