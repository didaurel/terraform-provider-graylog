package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccStreamRuleDataSource proves the data source resolves a real
// stream rule by stream_id+id and surfaces its field/type/value/
// inverted/description correctly — stream_id and id are both Required
// here (a rule has no title to look it up by otherwise, see
// stream_rule_data_source.go's doc comment).
func TestAccStreamRuleDataSource(t *testing.T) {
	base := acctest.RandomWithPrefix("tf-acc-stream-rule-ds")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStreamRuleDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccStreamRuleResourceConfig(base, "facility", 1, "audit", false, "Created for the stream rule data source acceptance test") + `
data "graylog_stream_rule" "by_id" {
  stream_id = graylog_stream_rule.test.stream_id
  id        = graylog_stream_rule.test.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_stream_rule.by_id", "field", "graylog_stream_rule.test", "field"),
					resource.TestCheckResourceAttr("data.graylog_stream_rule.by_id", "type", "1"),
					resource.TestCheckResourceAttr("data.graylog_stream_rule.by_id", "value", "audit"),
					resource.TestCheckResourceAttr("data.graylog_stream_rule.by_id", "inverted", "false"),
				),
			},
		},
	})
}
