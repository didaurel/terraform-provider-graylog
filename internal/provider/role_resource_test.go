package provider

import (
	"context"
	"fmt"
	"testing"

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
