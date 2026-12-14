package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccStreamDataSource covers both lookup paths added to resolve the
// "title alone is ambiguous" finding: by title (the original behavior)
// and by id (the new, unambiguous alternative — see ConfigValidators on
// streamDataSource).
func TestAccStreamDataSource(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-stream-ds")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStreamDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccStreamResourceConfig(title, "Created for the stream data source acceptance test", false) + `
data "graylog_stream" "by_title" {
  title = graylog_stream.test.title
}
`,
				Check: resource.TestCheckResourceAttrPair("data.graylog_stream.by_title", "id", "graylog_stream.test", "id"),
			},
			{
				Config: testAccProviderConfig() + testAccStreamResourceConfig(title, "Created for the stream data source acceptance test", false) + `
data "graylog_stream" "by_id" {
  id = graylog_stream.test.id
}
`,
				Check: resource.TestCheckResourceAttrPair("data.graylog_stream.by_id", "title", "graylog_stream.test", "title"),
			},
		},
	})
}
