package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccRoleResource(t *testing.T) {
	resourceName := "graylog_role.test"
	roleName := acctest.RandomWithPrefix("tf-acc-role")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckRoleDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccRoleResourceConfig(roleName, "Created by an acceptance test", []string{"streams:read"}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", roleName),
					resource.TestCheckResourceAttr(resourceName, "description", "Created by an acceptance test"),
					resource.TestCheckResourceAttr(resourceName, "permissions.#", "1"),
					resource.TestCheckTypeSetElemAttr(resourceName, "permissions.*", "streams:read"),
					resource.TestCheckResourceAttrSet(resourceName, "read_only"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
			// ImportState — this resource is addressed by "name", not an
			// "id" attribute: ImportStateId is required (default behavior
			// reads a nonexistent "id" and tries to import an empty name),
			// and so is ImportStateVerifyIdentifierAttribute (the verify
			// step also defaults to comparing on "id" otherwise). Both
			// found via real acceptance test run failures.
			{
				ResourceName:                         resourceName,
				ImportStateId:                        roleName,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "name",
			},
			// Update + Read
			{
				Config: testAccProviderConfig() + testAccRoleResourceConfig(roleName, "Updated description", []string{"streams:read", "dashboards:read"}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "description", "Updated description"),
					resource.TestCheckResourceAttr(resourceName, "permissions.#", "2"),
				),
			},
		},
	})
}

// testAccCheckRoleDestroy verifies every graylog_role in the test's final
// state is actually gone from Graylog, not just absent from Terraform
// state — Terraform's own post-destroy replan only confirms the latter.
func testAccCheckRoleDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_role" {
			continue
		}
		role, err := testAccClient().GetRole(context.Background(), rs.Primary.Attributes["name"])
		if err != nil {
			return fmt.Errorf("error checking role %s was destroyed: %w", rs.Primary.Attributes["name"], err)
		}
		if role != nil {
			return fmt.Errorf("role %s still exists in Graylog", rs.Primary.Attributes["name"])
		}
	}
	return nil
}

func testAccRoleResourceConfig(name, description string, permissions []string) string {
	perms := ""
	for i, p := range permissions {
		if i > 0 {
			perms += ", "
		}
		perms += fmt.Sprintf("%q", p)
	}
	return fmt.Sprintf(`
resource "graylog_role" "test" {
  name        = %q
  description = %q
  permissions = [%s]
}
`, name, description, perms)
}

func TestDescriptionValue(t *testing.T) {
	tests := []struct {
		name string
		d    types.String
		want string
	}{
		{name: "null", d: types.StringNull(), want: ""},
		{name: "unknown", d: types.StringUnknown(), want: ""},
		{name: "empty", d: types.StringValue(""), want: ""},
		{name: "value", d: types.StringValue("Read-only access"), want: "Read-only access"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := descriptionValue(tt.d); got != tt.want {
				t.Errorf("descriptionValue() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPermissionsValidator(t *testing.T) {
	strs := func(values ...string) types.Set {
		elems := make([]attr.Value, len(values))
		for i, v := range values {
			elems[i] = types.StringValue(v)
		}
		return types.SetValueMust(types.StringType, elems)
	}

	tests := []struct {
		name      string
		value     types.Set
		wantError bool
	}{
		{name: "null", value: types.SetNull(types.StringType)},
		{name: "unknown", value: types.SetUnknown(types.StringType)},
		{name: "empty set", value: strs()},
		{name: "valid permissions", value: strs("streams:read", "dashboards:read")},
		{name: "one empty permission", value: strs("streams:read", ""), wantError: true},
		{
			// e.g. "streams:read:${graylog_stream.x.id}" before the
			// stream exists: not an empty permission.
			name: "unknown element",
			value: types.SetValueMust(types.StringType, []attr.Value{
				types.StringValue("streams:read"), types.StringUnknown(),
			}),
		},
		{
			name: "unknown element next to an empty one",
			value: types.SetValueMust(types.StringType, []attr.Value{
				types.StringUnknown(), types.StringValue(""),
			}),
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := validator.SetRequest{Path: path.Root("permissions"), ConfigValue: tt.value}
			resp := &validator.SetResponse{}
			permissionsValidator{}.ValidateSet(context.Background(), req, resp)
			if resp.Diagnostics.HasError() != tt.wantError {
				t.Fatalf("ValidateSet() diags = %v, want error = %v", resp.Diagnostics, tt.wantError)
			}
			if tt.wantError {
				if got, want := resp.Diagnostics[0].Summary(), "Empty permission"; got != want {
					t.Errorf("summary = %q, want %q", got, want)
				}
			}
		})
	}
}

// TestAccRoleResourceStreamPermission creates a stream and a role granting
// access to it in the same apply: the permission is unknown at plan time,
// which permissionsValidator used to reject as an empty permission.
func TestAccRoleResourceStreamPermission(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc-role-stream")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckRoleDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccStreamResourceConfig(name, "Stream for the role permission test", true) + fmt.Sprintf(`
resource "graylog_role" "test" {
  name        = %q
  permissions = ["streams:read:${graylog_stream.test.id}"]
}
`, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("graylog_role.test", "permissions.#", "1"),
					func(s *terraform.State) error {
						stream, ok := s.RootModule().Resources["graylog_stream.test"]
						if !ok {
							return fmt.Errorf("graylog_stream.test not found in state")
						}
						return resource.TestCheckTypeSetElemAttr("graylog_role.test", "permissions.*", "streams:read:"+stream.Primary.ID)(s)
					},
				),
			},
		},
	})
}
