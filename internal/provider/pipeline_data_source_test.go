package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccPipelineDataSource covers both lookup paths (title and id).
// Pipeline titles are MongoDB-unique-enforced, but id is still offered
// as the unambiguous alternative, same as every other *ByTitle lookup.
func TestAccPipelineDataSource(t *testing.T) {
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_pipeline_ds"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckPipelineDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccPipelineResourceConfig(name, "Created for the pipeline data source acceptance test") + `
data "graylog_pipeline" "by_title" {
  title = graylog_pipeline.test.title
}
`,
				Check: resource.TestCheckResourceAttrPair("data.graylog_pipeline.by_title", "id", "graylog_pipeline.test", "id"),
			},
			{
				Config: testAccProviderConfig() + testAccPipelineResourceConfig(name, "Created for the pipeline data source acceptance test") + `
data "graylog_pipeline" "by_id" {
  id = graylog_pipeline.test.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_pipeline.by_id", "title", "graylog_pipeline.test", "title"),
					resource.TestCheckResourceAttrPair("data.graylog_pipeline.by_id", "source", "graylog_pipeline.test", "source"),
				),
			},
		},
	})
}
