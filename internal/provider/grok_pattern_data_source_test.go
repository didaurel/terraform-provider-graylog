package provider

import (
	"regexp"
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

// TestAccGrokPatternDataSourceNotFound proves the "not found" error path a
// user actually hits (a typo'd name/id) surfaces a clear error instead of
// an empty/zero-value result — audit n°32 flagged that no data source had
// any negative-path test coverage at all.
func TestAccGrokPatternDataSourceNotFound(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + `
data "graylog_grok_pattern" "missing" {
  name = "tf-acc-grok-pattern-that-does-not-exist"
}
`,
				ExpectError: regexp.MustCompile(`(?i)not found`),
			},
		},
	})
}

// TestAccGrokPatternDataSourceExactlyOneOf proves the ConfigValidators
// check (shared machinery across every title/name-keyed data source) does
// fire at plan time when neither name nor id is set — the third negative
// path audit n°32 flagged.
func TestAccGrokPatternDataSourceExactlyOneOf(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + `
data "graylog_grok_pattern" "neither" {
}
`,
				ExpectError: regexp.MustCompile(`(?i)exactly one of these attributes must be configured`),
			},
		},
	})
}
