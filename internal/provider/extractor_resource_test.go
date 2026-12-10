package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccExtractorResource(t *testing.T) {
	resourceName := "graylog_extractor.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccExtractorResourceConfig("tf-acc-test-extractor"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", "tf-acc-test-extractor"),
					resource.TestCheckResourceAttr(resourceName, "type", "regex"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "input_id"),
				),
			},
			// ImportState — composite ID (input_id/extractor_id), see
			// extractor_resource.go's ImportState.
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testAccExtractorImportStateIDFunc(resourceName),
			},
			// Update + Read
			{
				Config: testAccProviderConfig() + testAccExtractorResourceConfig("tf-acc-test-extractor-updated"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", "tf-acc-test-extractor-updated"),
				),
			},
		},
	})
}

// testAccExtractorImportStateIDFunc builds the "input_id/extractor_id"
// composite import ID from the previous step's state.
func testAccExtractorImportStateIDFunc(resourceName string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return "", fmt.Errorf("resource not found: %s", resourceName)
		}
		return fmt.Sprintf("%s/%s", rs.Primary.Attributes["input_id"], rs.Primary.Attributes["id"]), nil
	}
}

func testAccExtractorResourceConfig(title string) string {
	return fmt.Sprintf(`
resource "graylog_input" "test" {
  title = "tf-acc-test-extractor-input"
  type  = "org.graylog2.inputs.gelf.http.GELFHttpInput"

  configuration = jsonencode({
    bind_address     = "0.0.0.0"
    port             = 12204
    recv_buffer_size = 262144
  })
}

resource "graylog_extractor" "test" {
  input_id = graylog_input.test.id

  title           = %q
  type            = "regex"
  cursor_strategy = "copy"
  source_field    = "message"
  target_field    = "extracted"

  extractor_config = jsonencode({
    regex_value = "(\\d+)"
  })

  condition_type = "none"
}
`, title)
}
