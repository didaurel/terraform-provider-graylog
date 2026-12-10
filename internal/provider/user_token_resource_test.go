package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccUserTokenResource(t *testing.T) {
	resourceName := "graylog_user_token.test"
	base := acctest.RandomWithPrefix("tf-acc-token")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckUserTokenDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccUserTokenResourceConfig(base, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", base),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "user_id"),
					resource.TestCheckResourceAttrSet(resourceName, "token"),
					resource.TestCheckResourceAttrSet(resourceName, "expires_at"),
				),
			},
			// No ImportState step: this resource does not support
			// `terraform import` (see user_token_resource.go for why).
			// Changing "keepers" forces a destroy+recreate (Graylog has no
			// renew endpoint) — just confirm the apply succeeds and the
			// resource still carries a secret afterward.
			{
				Config: testAccProviderConfig() + testAccUserTokenResourceConfig(base, `
  keepers = {
    rotation = "2"
  }
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", base),
					resource.TestCheckResourceAttrSet(resourceName, "token"),
				),
			},
		},
	})
}

// testAccCheckUserTokenDestroy verifies every graylog_user_token in the
// test's final state is actually gone from Graylog, not just absent from
// Terraform state.
func testAccCheckUserTokenDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_user_token" {
			continue
		}
		token, err := testAccClient().GetToken(context.Background(), rs.Primary.Attributes["user_id"], rs.Primary.Attributes["id"])
		if err != nil {
			return fmt.Errorf("error checking user token %s was destroyed: %w", rs.Primary.Attributes["id"], err)
		}
		if token != nil {
			return fmt.Errorf("user token %s still exists in Graylog", rs.Primary.Attributes["id"])
		}
	}
	return nil
}

func testAccUserTokenResourceConfig(base, extra string) string {
	return fmt.Sprintf(`
resource "graylog_user" "test" {
  username   = "%[1]s-user"
  email      = "%[1]s-user@example.com"
  first_name = "Token"
  last_name  = "Tester"

  password_wo         = "a-strong-test-password-1"
  password_wo_version = "1"

  roles = []
}

resource "graylog_user_token" "test" {
  user_id   = graylog_user.test.id
  name      = %[1]q
  token_ttl = "P1D"
%[2]s
}
`, base, extra)
}
