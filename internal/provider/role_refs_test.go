package provider

import (
	"reflect"
	"strings"
	"testing"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var testRoles = []client.AuthzRole{
	{ID: "id-reader", Name: "Reader"},
	{ID: "id-admin", Name: "Admin"},
	{ID: "id-views", Name: "Views Manager"},
}

func TestResolveRoleRefs(t *testing.T) {
	tests := []struct {
		name    string
		refs    []string
		want    []string
		wantErr string
	}{
		{"empty", []string{}, []string{}, ""},
		{"names", []string{"Reader", "Views Manager"}, []string{"id-reader", "id-views"}, ""},
		{"ids", []string{"id-admin"}, []string{"id-admin"}, ""},
		{"mixed", []string{"Reader", "id-admin"}, []string{"id-admin", "id-reader"}, ""},
		{"unknown, listed sorted", []string{"Zed", "Reader", "Alpha"}, nil, `no role with this name or ID: "Alpha", "Zed"`},
		{"case-sensitive", []string{"reader"}, nil, `"reader"`},
		{"same role by name and ID", []string{"Reader", "id-reader"}, nil, "reference the same role"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveRoleRefs(tt.refs, testRoles)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRoleRefsForState(t *testing.T) {
	tests := []struct {
		name   string
		stored []string
		prior  []string
		want   []string
	}{
		{"names kept as names", []string{"id-reader"}, []string{"Reader"}, []string{"Reader"}},
		{"IDs kept as IDs (0.1.9 configs)", []string{"id-reader"}, []string{"id-reader"}, []string{"id-reader"}},
		{"mixed", []string{"id-reader", "id-admin"}, []string{"Reader", "id-admin"}, []string{"Reader", "id-admin"}},
		{"no reference (import): names", []string{"id-admin"}, nil, []string{"Admin"}},
		{"name stored by 0.1.8 kept as is", []string{"Reader"}, []string{"Reader"}, []string{"Reader"}},
		{"deleted role ID kept as is", []string{"id-gone"}, []string{"Old"}, []string{"id-gone"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := roleRefsForState(tt.stored, tt.prior, testRoles); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
