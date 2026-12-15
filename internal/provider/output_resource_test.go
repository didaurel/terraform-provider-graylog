package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccOutputResource(t *testing.T) {
	resourceName := "graylog_output.test"
	title := acctest.RandomWithPrefix("tf-acc-output")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckOutputDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccOutputResourceConfig(title, "relay.example.com"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttr(resourceName, "type", "org.graylog2.outputs.GelfOutput"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "creator_user_id"),
					resource.TestCheckResourceAttrSet(resourceName, "created_at"),
				),
			},
			// ImportState
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Update (configuration, full replace) + Read — also proves
			// created_at doesn't drift after an update (see
			// UpdateOutput's doc comment on the created_at format quirk).
			{
				Config: testAccProviderConfig() + testAccOutputResourceConfig(title, "relay2.example.com"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
		},
	})
}

// testAccCheckOutputDestroy verifies every graylog_output in the test's
// final state is actually gone from Graylog, not just absent from
// Terraform state.
func testAccCheckOutputDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_output" {
			continue
		}
		output, err := testAccClient().GetOutput(context.Background(), rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("error checking output %s was destroyed: %w", rs.Primary.ID, err)
		}
		if output != nil {
			return fmt.Errorf("output %s still exists in Graylog", rs.Primary.ID)
		}
	}
	return nil
}

func testAccOutputResourceConfig(title, hostname string) string {
	return fmt.Sprintf(`
resource "graylog_output" "test" {
  title = %q
  type  = "org.graylog2.outputs.GelfOutput"

  configuration = jsonencode({
    hostname = %q
    port     = 12201
    protocol = "UDP"
  })
}
`, title, hostname)
}
