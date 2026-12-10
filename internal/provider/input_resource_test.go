package provider

import (
	"context"
	"fmt"
	"math/rand"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccInputResource(t *testing.T) {
	resourceName := "graylog_input.test"
	title := acctest.RandomWithPrefix("tf-acc-input")
	port := 20000 + rand.Intn(10000)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckInputDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccInputResourceConfig(title, port),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttr(resourceName, "type", "org.graylog2.inputs.gelf.http.GELFHttpInput"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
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
				Config: testAccProviderConfig() + testAccInputResourceConfig(title, port+1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
		},
	})
}

// testAccCheckInputDestroy verifies every graylog_input in the test's
// final state is actually gone from Graylog, not just absent from
// Terraform state.
func testAccCheckInputDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_input" {
			continue
		}
		input, err := testAccClient().GetInput(context.Background(), rs.Primary.Attributes["id"])
		if err != nil {
			return fmt.Errorf("error checking input %s was destroyed: %w", rs.Primary.Attributes["id"], err)
		}
		if input != nil {
			return fmt.Errorf("input %s still exists in Graylog", rs.Primary.Attributes["id"])
		}
	}
	return nil
}

func testAccInputResourceConfig(title string, port int) string {
	return fmt.Sprintf(`
resource "graylog_input" "test" {
  title = %q
  type  = "org.graylog2.inputs.gelf.http.GELFHttpInput"

  configuration = jsonencode({
    bind_address     = "0.0.0.0"
    port             = %d
    recv_buffer_size = 262144
  })
}
`, title, port)
}
