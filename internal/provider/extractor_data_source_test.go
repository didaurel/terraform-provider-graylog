package provider

import (
	"math/rand"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccExtractorDataSource proves the data source resolves a real
// extractor by input_id+title (and by input_id+id) and surfaces its
// type/cursor_strategy/source_field/target_field correctly.
func TestAccExtractorDataSource(t *testing.T) {
	base := acctest.RandomWithPrefix("tf-acc-extractor-ds")
	port := 20000 + rand.Intn(10000)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckExtractorDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccExtractorResourceConfig(base, base, port) + `
data "graylog_extractor" "by_title" {
  input_id = graylog_extractor.test.input_id
  title    = graylog_extractor.test.title
}

data "graylog_extractor" "by_id" {
  input_id = graylog_extractor.test.input_id
  id       = graylog_extractor.test.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_extractor.by_title", "id", "graylog_extractor.test", "id"),
					resource.TestCheckResourceAttrPair("data.graylog_extractor.by_id", "title", "graylog_extractor.test", "title"),
					resource.TestCheckResourceAttr("data.graylog_extractor.by_title", "type", "regex"),
					resource.TestCheckResourceAttr("data.graylog_extractor.by_title", "source_field", "message"),
					resource.TestCheckResourceAttr("data.graylog_extractor.by_title", "target_field", "extracted"),
				),
			},
		},
	})
}
