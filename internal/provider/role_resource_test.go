package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccRoleResource(t *testing.T) {
	resourceName := "graylog_role.test"
	roleName := "tf-acc-test-role"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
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
		// Destroy is checked automatically at the end of the test run (the
		// framework re-plans after destroy and expects the resource to be
		// gone from the API).
	})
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
