package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccEntityShareDataSource proves the data source resolves a real
// entity's shares by entity_grn and surfaces grantee_capabilities
// correctly — entity_grn is the only real identifier here (see
// entity_share_data_source.go's doc comment).
func TestAccEntityShareDataSource(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-entity-share-ds")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEntityShareDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccEntityShareResourceConfig(title, "view") + `
data "graylog_entity_share" "by_grn" {
  entity_grn = graylog_entity_share.test.entity_grn
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_entity_share.by_grn", "id", "graylog_entity_share.test", "id"),
					resource.TestCheckResourceAttr("data.graylog_entity_share.by_grn", "grantee_capabilities.%", "1"),
					resource.TestCheckResourceAttr("data.graylog_entity_share.by_grn", "grantee_capabilities.grn::::builtin-team:everyone", "view"),
				),
			},
		},
	})
}
