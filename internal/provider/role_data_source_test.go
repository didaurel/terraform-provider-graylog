package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccRoleDataSource proves the data source resolves a real role by
// name and surfaces its description/permissions/read_only correctly —
// this data source existed since v0.1.0 with no acceptance test at all
// until now.
func TestAccRoleDataSource(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc-role-ds")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckRoleDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccRoleResourceConfig(name, "Created for the role data source acceptance test", []string{"streams:read"}) + `
data "graylog_role" "by_name" {
  name = graylog_role.test.name
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_role.by_name", "description", "graylog_role.test", "description"),
					resource.TestCheckResourceAttr("data.graylog_role.by_name", "permissions.#", "1"),
					resource.TestCheckTypeSetElemAttr("data.graylog_role.by_name", "permissions.*", "streams:read"),
					resource.TestCheckResourceAttr("data.graylog_role.by_name", "read_only", "false"),
					resource.TestCheckResourceAttrPair("data.graylog_role.by_name", "id", "graylog_role.test", "id"),
				),
			},
		},
	})
}
