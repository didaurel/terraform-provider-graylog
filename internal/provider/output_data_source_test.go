package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccOutputDataSource covers both lookup paths (title and id), same
// reasoning as graylog_stream's data source: output titles aren't
// enforced unique by Graylog either.
func TestAccOutputDataSource(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-output-ds")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckOutputDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccOutputResourceConfig(title, "relay.example.com") + `
data "graylog_output" "by_title" {
  title = graylog_output.test.title
}
`,
				Check: resource.TestCheckResourceAttrPair("data.graylog_output.by_title", "id", "graylog_output.test", "id"),
			},
			{
				Config: testAccProviderConfig() + testAccOutputResourceConfig(title, "relay.example.com") + `
data "graylog_output" "by_id" {
  id = graylog_output.test.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_output.by_id", "title", "graylog_output.test", "title"),
					resource.TestCheckResourceAttr("data.graylog_output.by_id", "type", "org.graylog2.outputs.GelfOutput"),
				),
			},
		},
	})
}
