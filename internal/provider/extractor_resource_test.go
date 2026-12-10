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

func TestAccExtractorResource(t *testing.T) {
	resourceName := "graylog_extractor.test"
	base := acctest.RandomWithPrefix("tf-acc-extractor")
	port := 20000 + rand.Intn(10000)
	title := base
	updatedTitle := base + "-updated"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckExtractorDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccExtractorResourceConfig(base, title, port),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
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
				Config: testAccProviderConfig() + testAccExtractorResourceConfig(base, updatedTitle, port),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", updatedTitle),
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

// testAccCheckExtractorDestroy verifies every graylog_extractor in the
// test's final state is actually gone from Graylog, not just absent from
// Terraform state.
func testAccCheckExtractorDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_extractor" {
			continue
		}
		extractor, err := testAccClient().GetExtractor(context.Background(), rs.Primary.Attributes["input_id"], rs.Primary.Attributes["id"])
		if err != nil {
			return fmt.Errorf("error checking extractor %s was destroyed: %w", rs.Primary.Attributes["id"], err)
		}
		if extractor != nil {
			return fmt.Errorf("extractor %s still exists in Graylog", rs.Primary.Attributes["id"])
		}
	}
	return nil
}

func testAccExtractorResourceConfig(base, title string, port int) string {
	return fmt.Sprintf(`
resource "graylog_input" "test" {
  title = "%[1]s-input"
  type  = "org.graylog2.inputs.gelf.http.GELFHttpInput"

  configuration = jsonencode({
    bind_address     = "0.0.0.0"
    port             = %[3]d
    recv_buffer_size = 262144
  })
}

resource "graylog_extractor" "test" {
  input_id = graylog_input.test.id

  title           = %[2]q
  type            = "regex"
  cursor_strategy = "copy"
  source_field    = "message"
  target_field    = "extracted"

  extractor_config = jsonencode({
    regex_value = "(\\d+)"
  })

  condition_type = "none"
}
`, base, title, port)
}
