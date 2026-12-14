package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccStreamResource(t *testing.T) {
	resourceName := "graylog_stream.test"
	title := acctest.RandomWithPrefix("tf-acc-stream")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStreamDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccStreamResourceConfig(title, "Created by an acceptance test", false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttr(resourceName, "description", "Created by an acceptance test"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "index_set_id"),
					// Create must leave the stream active, not paused
					resource.TestCheckResourceAttr(resourceName, "disabled", "false"),
				),
			},
			// ImportState
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Update + Read
			{
				Config: testAccProviderConfig() + testAccStreamResourceConfig(title, "Updated description", false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "description", "Updated description"),
				),
			},
			// Pause it (disabled=true) — proves Update calls PauseStream,
			// not just Create's ResumeStream path.
			{
				Config: testAccProviderConfig() + testAccStreamResourceConfig(title, "Updated description", true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "disabled", "true"),
				),
			},
			// Resume it again (disabled=false) — proves toggling back works.
			{
				Config: testAccProviderConfig() + testAccStreamResourceConfig(title, "Updated description", false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "disabled", "false"),
				),
			},
		},
	})
}

// testAccCheckStreamDestroy verifies every graylog_stream in the test's
// final state is actually gone from Graylog, not just absent from
// Terraform state.
func testAccCheckStreamDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_stream" {
			continue
		}
		stream, err := testAccClient().GetStream(context.Background(), rs.Primary.Attributes["id"])
		if err != nil {
			return fmt.Errorf("error checking stream %s was destroyed: %w", rs.Primary.Attributes["id"], err)
		}
		if stream != nil {
			return fmt.Errorf("stream %s still exists in Graylog", rs.Primary.Attributes["id"])
		}
	}
	return nil
}

func testAccStreamResourceConfig(title, description string, disabled bool) string {
	return fmt.Sprintf(`
resource "graylog_index_set" "test" {
  title       = "%[1]s-index-set"
  description = "Index set used by the stream acceptance test"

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
  title       = %[1]q
  description = %[2]q
  disabled    = %[3]t

  index_set_id                       = graylog_index_set.test.id
  matching_type                      = "AND"
  remove_matches_from_default_stream = false
}
`, title, description, disabled)
}
