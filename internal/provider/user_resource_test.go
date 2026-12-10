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
				Config: testAccProviderConfig() + testAccUserResourceConfig(username, "Jane", "Doe", "1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "username", username),
					resource.TestCheckResourceAttr(resourceName, "email", username+"@example.com"),
					resource.TestCheckResourceAttr(resourceName, "first_name", "Jane"),
					resource.TestCheckResourceAttr(resourceName, "last_name", "Doe"),
					resource.TestCheckResourceAttr(resourceName, "roles.#", "1"),
					resource.TestCheckNoResourceAttr(resourceName, "password_wo"),
				),
			},
			// ImportState — addressed by "username" (see role_resource_test.go
			// for why ImportStateId and ImportStateVerifyIdentifierAttribute
			// are both required here). password_wo is WriteOnly (always null,
			// so it matches trivially) but password_wo_version is a
			// Terraform-only trigger the Graylog API never returns, same
			// category as graylog_index_set's delete_indices_on_destroy —
			// it can't be verified against the imported state either.
			{
				ResourceName:                         resourceName,
				ImportStateId:                        username,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "username",
				ImportStateVerifyIgnore:              []string{"password_wo", "password_wo_version"},
			},
			// Update + Read — also bumps password_wo_version, to exercise
			// the "write-only value alone can't trigger a diff" trigger
			// mechanism (the new password itself isn't assertable).
			{
				Config: testAccProviderConfig() + testAccUserResourceConfig(username, "Janet", "Doe", "2"),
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

func testAccUserResourceConfig(username, firstName, lastName, passwordWOVersion string) string {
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

  password_wo         = "a-strong-test-password-1"
  password_wo_version = %q

  roles = [graylog_role.test.name]
}
`, username, username, username, firstName, lastName, passwordWOVersion)
}
