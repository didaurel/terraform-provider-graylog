package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccUserResource(t *testing.T) {
	resourceName := "graylog_user.test"
	username := acctest.RandomWithPrefix("tf-acc-user")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckUserDestroy,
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

// testAccCheckUserDestroy verifies every graylog_user in the test's final
// state is actually gone from Graylog, not just absent from Terraform
// state.
func testAccCheckUserDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_user" {
			continue
		}
		user, err := testAccClient().GetUser(context.Background(), rs.Primary.Attributes["username"])
		if err != nil {
			return fmt.Errorf("error checking user %s was destroyed: %w", rs.Primary.Attributes["username"], err)
		}
		if user != nil {
			return fmt.Errorf("user %s still exists in Graylog", rs.Primary.Attributes["username"])
		}
	}
	return nil
}

func testAccUserResourceConfig(username, firstName, lastName string) string {
	return fmt.Sprintf(`
resource "graylog_role" "test" {
  name        = "%s-role"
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
`, username, username, username, firstName, lastName)
}
