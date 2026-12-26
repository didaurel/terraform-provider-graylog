package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccUserDataSource proves the data source resolves a real user by
// username and surfaces email/first_name/last_name/full_name/roles
// correctly — this data source existed since v0.1.0 with no acceptance
// test at all until now.
func TestAccUserDataSource(t *testing.T) {
	username := acctest.RandomWithPrefix("tf-acc-user-ds")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckUserDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccUserResourceConfig(username, "Test", "User", "tf-acc-user-ds-password-123", "1") + `
data "graylog_user" "by_username" {
  username = graylog_user.test.username
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_user.by_username", "id", "graylog_user.test", "id"),
					resource.TestCheckResourceAttrPair("data.graylog_user.by_username", "email", "graylog_user.test", "email"),
					resource.TestCheckResourceAttr("data.graylog_user.by_username", "first_name", "Test"),
					resource.TestCheckResourceAttr("data.graylog_user.by_username", "last_name", "User"),
					resource.TestCheckResourceAttrSet("data.graylog_user.by_username", "full_name"),
					resource.TestCheckResourceAttr("data.graylog_user.by_username", "roles.#", "1"),
				),
			},
		},
	})
}
