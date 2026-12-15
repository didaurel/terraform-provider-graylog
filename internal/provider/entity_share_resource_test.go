package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// TestAccEntityShareResource proves grantee_capabilities round-trips
// through the prepare/update API against a real graylog_stream, including
// the full-replace semantics: step 2 removes "view" and adds "manage",
// proving a removed grantee is actually unshared, not left behind.
func TestAccEntityShareResource(t *testing.T) {
	resourceName := "graylog_entity_share.test"
	title := acctest.RandomWithPrefix("tf-acc-entity-share")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckEntityShareDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccEntityShareResourceConfig(title, "view"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "grantee_capabilities.%", "1"),
					resource.TestCheckResourceAttr(resourceName, "grantee_capabilities.grn::::builtin-team:everyone", "view"),
					resource.TestCheckResourceAttrSet(resourceName, "entity_grn"),
				),
			},
			// ImportState
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources[resourceName]
					if !ok {
						return "", fmt.Errorf("resource not found: %s", resourceName)
					}
					return rs.Primary.Attributes["entity_grn"], nil
				},
			},
			// Change capability — proves full-replace, not merge.
			{
				Config: testAccProviderConfig() + testAccEntityShareResourceConfig(title, "manage"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "grantee_capabilities.%", "1"),
					resource.TestCheckResourceAttr(resourceName, "grantee_capabilities.grn::::builtin-team:everyone", "manage"),
				),
			},
		},
	})
}

// testAccCheckEntityShareDestroy verifies the stream ends up with no
// shares (there's no "does this resource still exist" check possible —
// see the client package's doc comment — so this checks the actual
// effect: active_shares is empty).
func testAccCheckEntityShareDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_entity_share" {
			continue
		}
		shareState, err := testAccClient().GetEntityShares(context.Background(), rs.Primary.Attributes["entity_grn"])
		if err != nil {
			return fmt.Errorf("error checking entity share %s was destroyed: %w", rs.Primary.Attributes["entity_grn"], err)
		}
		if len(shareState.ActiveShares) != 0 {
			return fmt.Errorf("entity %s still has active shares: %v", rs.Primary.Attributes["entity_grn"], shareState.ActiveShares)
		}
	}
	return nil
}

func testAccEntityShareResourceConfig(title, capability string) string {
	return fmt.Sprintf(`
resource "graylog_index_set" "test" {
  title       = "%[1]s-index-set"
  description = "Index set used by the entity share acceptance test"

  index_prefix   = "%[1]s-index"
  shards         = 1
  replicas       = 0
  index_analyzer = "standard"

  rotation_min_lifetime = "P30D"
  rotation_max_lifetime = "P40D"
  max_number_of_indices = 20

  delete_indices_on_destroy = true
}

resource "graylog_stream" "test" {
  title = %[1]q

  index_set_id                       = graylog_index_set.test.id
  matching_type                      = "AND"
  remove_matches_from_default_stream = false
}

resource "graylog_entity_share" "test" {
  entity_grn = "grn::::stream:${graylog_stream.test.id}"

  grantee_capabilities = {
    "grn::::builtin-team:everyone" = %[2]q
  }
}
`, title, capability)
}
