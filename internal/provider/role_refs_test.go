package provider

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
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

// TestLDAPModifyPlanWithoutClient: with the provider not configured (nil
// client, e.g. terraform validate without credentials), ModifyPlan must not
// try to resolve default_roles through the API.
func TestLDAPModifyPlanWithoutClient(t *testing.T) {
	ctx := context.Background()
	r := &ldapAuthenticationBackendResource{}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	if diags := plan.SetAttribute(ctx, path.Root("default_roles"), []string{"Reader"}); diags.HasError() {
		t.Fatalf("building the plan: %v", diags)
	}
	config := tfsdk.Config(plan)
	req := resource.ModifyPlanRequest{Plan: plan, Config: config, State: tfsdk.State{Schema: plan.Schema, Raw: tftypes.NewValue(plan.Raw.Type(), nil)}}
	resp := &resource.ModifyPlanResponse{Plan: plan}

	r.ModifyPlan(ctx, req, resp) // must not panic on the nil client
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
}

// TestLDAPPlanDefaultRoleIDs covers planDefaultRoleIDs with a client:
// default_role_ids is planned as default_roles resolved to IDs, unknown
// while any of default_roles is, and an unknown role fails the plan.
func TestLDAPPlanDefaultRoleIDs(t *testing.T) {
	ctx := context.Background()
	r := &ldapAuthenticationBackendResource{}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	run := func(t *testing.T, c *client.GraylogClient, defaultRoles types.Set) *resource.ModifyPlanResponse {
		t.Helper()
		plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
		if diags := plan.SetAttribute(ctx, path.Root("default_roles"), defaultRoles); diags.HasError() {
			t.Fatalf("building the plan: %v", diags)
		}
		req := resource.ModifyPlanRequest{Plan: plan, Config: tfsdk.Config(plan), State: tfsdk.State{Schema: plan.Schema, Raw: tftypes.NewValue(plan.Raw.Type(), nil)}}
		resp := &resource.ModifyPlanResponse{Plan: plan}
		(&ldapAuthenticationBackendResource{client: c}).planDefaultRoleIDs(ctx, req, resp)
		return resp
	}
	plannedIDs := func(t *testing.T, resp *resource.ModifyPlanResponse) types.Set {
		t.Helper()
		var ids types.Set
		if diags := resp.Plan.GetAttribute(ctx, path.Root("default_role_ids"), &ids); diags.HasError() {
			t.Fatalf("reading default_role_ids: %v", diags)
		}
		return ids
	}
	set := func(values ...attr.Value) types.Set { return types.SetValueMust(types.StringType, values) }

	t.Run("names and IDs planned as IDs", func(t *testing.T) {
		_, c := newFakeGraylog(t, rolesRoute(t))
		resp := run(t, c, set(types.StringValue("Reader"), types.StringValue("id-admin")))
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diags: %v", resp.Diagnostics)
		}
		if got, want := sortedStrings(t, plannedIDs(t, resp)), []string{"id-admin", "id-reader"}; !reflect.DeepEqual(got, want) {
			t.Errorf("default_role_ids = %v, want %v", got, want)
		}
	})

	t.Run("no default roles: empty, no API call", func(t *testing.T) {
		f, c := newFakeGraylog(t, nil)
		resp := run(t, c, set())
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diags: %v", resp.Diagnostics)
		}
		if ids := plannedIDs(t, resp); ids.IsNull() || ids.IsUnknown() || len(ids.Elements()) != 0 {
			t.Errorf("default_role_ids = %v, want an empty set", ids)
		}
		if got := f.recorded(); len(got) != 0 {
			t.Errorf("requests = %v, want none", got)
		}
	})

	t.Run("an unknown element: unknown, no API call", func(t *testing.T) {
		// e.g. default_roles = [graylog_role.new.id] before the role exists.
		f, c := newFakeGraylog(t, nil)
		resp := run(t, c, set(types.StringValue("Reader"), types.StringUnknown()))
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diags: %v", resp.Diagnostics)
		}
		if ids := plannedIDs(t, resp); !ids.IsUnknown() {
			t.Errorf("default_role_ids = %v, want unknown", ids)
		}
		if got := f.recorded(); len(got) != 0 {
			t.Errorf("requests = %v, want none", got)
		}
	})

	t.Run("unknown role fails the plan", func(t *testing.T) {
		_, c := newFakeGraylog(t, rolesRoute(t))
		resp := run(t, c, set(types.StringValue("Nope")))
		if errorSummary(resp.Diagnostics) != "Invalid default_roles" {
			t.Fatalf("diags = %v, want an \"Invalid default_roles\" error", resp.Diagnostics)
		}
	})
}
