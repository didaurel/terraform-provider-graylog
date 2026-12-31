package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccSidecarConfigurationDataSource(t *testing.T) {
	name := "tf-acc-ds-configuration-" + acctest.RandString(8)
	config := testAccProviderConfig() + fmt.Sprintf(`
data "graylog_sidecar_collector" "filebeat" {
  name                  = "filebeat"
  node_operating_system = "linux"
}

resource "graylog_sidecar_configuration" "test" {
  name         = %q
  collector_id = data.graylog_sidecar_collector.filebeat.id
  color        = "#00ff00"
  tags         = ["tf-acc", "tf-acc-ds"]
  template     = <<-EOT
    filebeat.inputs:
      - type: filestream
        id: tf-acc-ds
        paths:
          - /var/log/tf-acc-ds/*.log
  EOT
}

data "graylog_sidecar_configuration" "by_id" {
  id = graylog_sidecar_configuration.test.id
}

data "graylog_sidecar_configuration" "by_name" {
  name = graylog_sidecar_configuration.test.name
}
`, name)
	check := func(dataSource string) resource.TestCheckFunc {
		checks := []resource.TestCheckFunc{resource.TestCheckResourceAttr(dataSource, "tags.#", "2")}
		for _, attr := range []string{"id", "name", "collector_id", "color", "template"} {
			checks = append(checks, resource.TestCheckResourceAttrPair(dataSource, attr, "graylog_sidecar_configuration.test", attr))
		}
		return resource.ComposeAggregateTestCheckFunc(checks...)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckSidecarConfigurationDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					check("data.graylog_sidecar_configuration.by_id"),
					check("data.graylog_sidecar_configuration.by_name"),
				),
			},
			{
				Config: testAccProviderConfig() + fmt.Sprintf(`
data "graylog_sidecar_configuration" "missing" {
  name = "tf-acc-no-such-configuration-%s"
}
`, acctest.RandString(8)),
				ExpectError: regexp.MustCompile("No sidecar configuration with name"),
			},
		},
	})
}
