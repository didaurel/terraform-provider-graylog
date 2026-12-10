package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccInputResource(t *testing.T) {
	resourceName := "graylog_input.test"
	title := "tf-acc-test-input"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccInputResourceConfig(title, 12201),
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
				Config: testAccProviderConfig() + testAccInputResourceConfig(title, 12202),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
		},
	})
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
