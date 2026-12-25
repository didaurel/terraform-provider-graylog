package provider

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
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
				Config: testAccProviderConfig() + testAccUserResourceConfig(username, "Jane", "Doe", "initial-password-1", "1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "username", username),
					resource.TestCheckResourceAttr(resourceName, "email", username+"@example.com"),
					resource.TestCheckResourceAttr(resourceName, "first_name", "Jane"),
					resource.TestCheckResourceAttr(resourceName, "last_name", "Doe"),
					resource.TestCheckResourceAttr(resourceName, "roles.#", "1"),
					resource.TestCheckNoResourceAttr(resourceName, "password_wo"),
					// Graylog's PUT /users/{id} silently ignores a password
					// field (confirmed empirically) — the only real proof a
					// password took effect is actually authenticating with
					// it, since the API never echoes it back.
					testAccCheckUserPasswordWorks(username, "initial-password-1"),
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
			// Update + Read — also bumps password_wo_version with a
			// genuinely different password, to actually exercise the
			// rotation path (ChangePassword), not just the "write-only
			// value alone can't trigger a diff" trigger mechanism.
			{
				Config: testAccProviderConfig() + testAccUserResourceConfig(username, "Janet", "Doe", "rotated-password-2", "2"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "first_name", "Janet"),
					testAccCheckUserPasswordWorks(username, "rotated-password-2"),
				),
			},
			// Removing "roles" entirely must actually revoke every role
			// (Default: an empty set), not silently keep whatever was
			// assigned before — same Optional+Computed-without-Default
			// footgun as graylog_event_definition's "enabled", but here
			// the stale value would be an unrevoked permission, not just
			// a cosmetic one (audit n°17). Confirmed empirically that
			// Graylog accepts and echoes back "roles": [] as-is, no
			// forced default role.
			{
				Config: testAccProviderConfig() + testAccUserResourceConfigNoRoles(username, "Janet", "Doe", "rotated-password-2", "2"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "roles.#", "0"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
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

// testAccCheckUserPasswordWorks verifies username can actually
// authenticate with password via Basic auth — the only real way to
// confirm a password rotation took effect, since Graylog never returns
// the password itself to compare against.
func testAccCheckUserPasswordWorks(username, password string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		c := client.NewGraylogClient(os.Getenv("GRAYLOG_ENDPOINT"), username, password)
		user, err := c.GetUser(context.Background(), username)
		if err != nil {
			return fmt.Errorf("authenticating as %s with the expected password failed: %w", username, err)
		}
		if user == nil {
			return fmt.Errorf("authenticated as %s but GetUser unexpectedly returned nil", username)
		}
		return nil
	}
}

func testAccUserResourceConfig(username, firstName, lastName, password, passwordWOVersion string) string {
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

  password_wo         = %q
  password_wo_version = %q

  roles = [graylog_role.test.name]
}
`, username, username, username, firstName, lastName, password, passwordWOVersion)
}

// testAccUserResourceConfigNoRoles is testAccUserResourceConfig without
// the "roles" line at all, to prove removing it reverts to an empty
// set (see this file's TestAccUserResource final step).
// graylog_role.test stays declared but unreferenced — harmless, and
// keeping the rest of the config identical isolates "roles" as the
// only real difference between the two plans.
func testAccUserResourceConfigNoRoles(username, firstName, lastName, password, passwordWOVersion string) string {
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

  password_wo         = %q
  password_wo_version = %q
}
`, username, username, username, firstName, lastName, password, passwordWOVersion)
}
