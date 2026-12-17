package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccPipelineRuleDataSource covers both lookup paths (title and id).
// Pipeline rule titles are MongoDB-unique-enforced, but id is still
// offered as the unambiguous alternative, same as every other *ByTitle
// lookup.
func TestAccPipelineRuleDataSource(t *testing.T) {
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_pipeline_rule_ds"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckPipelineRuleDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccPipelineRuleResourceConfig(name, "Created for the pipeline rule data source acceptance test") + `
data "graylog_pipeline_rule" "by_title" {
  title = graylog_pipeline_rule.test.title
}
`,
				Check: resource.TestCheckResourceAttrPair("data.graylog_pipeline_rule.by_title", "id", "graylog_pipeline_rule.test", "id"),
			},
			{
				Config: testAccProviderConfig() + testAccPipelineRuleResourceConfig(name, "Created for the pipeline rule data source acceptance test") + `
data "graylog_pipeline_rule" "by_id" {
  id = graylog_pipeline_rule.test.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_pipeline_rule.by_id", "title", "graylog_pipeline_rule.test", "title"),
					resource.TestCheckResourceAttrPair("data.graylog_pipeline_rule.by_id", "source", "graylog_pipeline_rule.test", "source"),
				),
			},
		},
	})
}
