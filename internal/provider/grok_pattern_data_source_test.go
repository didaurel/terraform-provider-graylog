package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccGrokPatternDataSource covers both lookup paths (name and id).
func TestAccGrokPatternDataSource(t *testing.T) {
	// No hyphen, same precaution as the grok pattern resource's own test.
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_grok_ds"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGrokPatternDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccGrokPatternResourceConfig(name, `\d+`) + `
data "graylog_grok_pattern" "by_name" {
  name = graylog_grok_pattern.test.name
}
`,
				Check: resource.TestCheckResourceAttrPair("data.graylog_grok_pattern.by_name", "id", "graylog_grok_pattern.test", "id"),
			},
			{
				Config: testAccProviderConfig() + testAccGrokPatternResourceConfig(name, `\d+`) + `
data "graylog_grok_pattern" "by_id" {
  id = graylog_grok_pattern.test.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.graylog_grok_pattern.by_id", "name", "graylog_grok_pattern.test", "name"),
					resource.TestCheckResourceAttrPair("data.graylog_grok_pattern.by_id", "pattern", "graylog_grok_pattern.test", "pattern"),
				),
			},
		},
	})
}
