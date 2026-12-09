package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccUserResource(t *testing.T) {
	resourceName := "graylog_user.test"
	username := "tf-acc-test-user"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccUserResourceConfig(username, "Jane", "Doe"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "username", username),
					resource.TestCheckResourceAttr(resourceName, "email", username+"@example.com"),
					resource.TestCheckResourceAttr(resourceName, "first_name", "Jane"),
					resource.TestCheckResourceAttr(resourceName, "last_name", "Doe"),
					resource.TestCheckResourceAttr(resourceName, "roles.#", "1"),
				),
			},
			// ImportState — addressed by "username" (see role_resource_test.go
			// for why ImportStateId and ImportStateVerifyIdentifierAttribute
			// are both required here). password is also write-only (Graylog
			// never returns it), so it can't be verified against the
			// imported state either.
			{
				ResourceName:                         resourceName,
				ImportStateId:                        username,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "username",
				ImportStateVerifyIgnore:              []string{"password"},
			},
			// Update + Read
			{
				Config: testAccProviderConfig() + testAccUserResourceConfig(username, "Janet", "Doe"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "first_name", "Janet"),
				),
			},
		},
	})
}

func testAccUserResourceConfig(username, firstName, lastName string) string {
	return fmt.Sprintf(`
resource "graylog_role" "test" {
  name        = "tf-acc-test-user-role"
  description = "Role used by the user acceptance test"
  permissions = ["streams:read"]
}

resource "graylog_user" "test" {
  username   = %q
  email      = "%s@example.com"
  first_name = %q
  last_name  = %q
  password   = "a-strong-test-password-1"

  roles = [graylog_role.test.name]
}
`, username, username, firstName, lastName)
}
