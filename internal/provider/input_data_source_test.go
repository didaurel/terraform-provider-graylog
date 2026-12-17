package provider

import (
	"math/rand"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccInputDataSource covers both lookup paths (title and id), same
// reasoning as graylog_stream's data source: input titles aren't
// enforced unique by Graylog either.
func TestAccInputDataSource(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-input-ds")
	port := 20000 + rand.Intn(10000)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckInputDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccInputResourceConfig(title, port, true) + `
data "graylog_input" "by_title" {
  title = graylog_input.test.title
}
`,
				Check: resource.TestCheckResourceAttrPair("data.graylog_input.by_title", "id", "graylog_input.test", "id"),
			},
			{
				Config: testAccProviderConfig() + testAccInputResourceConfig(title, port, true) + `
data "graylog_input" "by_id" {
  id = graylog_input.test.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_input.by_id", "title", "graylog_input.test", "title"),
					resource.TestCheckResourceAttr("data.graylog_input.by_id", "type", "org.graylog2.inputs.gelf.http.GELFHttpInput"),
					resource.TestCheckResourceAttr("data.graylog_input.by_id", "global", "true"),
				),
			},
		},
	})
}
