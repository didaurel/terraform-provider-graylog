package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccSidecarCollectorResource(t *testing.T) {
	resourceName := "graylog_sidecar_collector.test"
	name := acctest.RandomWithPrefix("tf-acc-collector")
	config := func(os, path, extra string) string {
		return testAccProviderConfig() + fmt.Sprintf(`
resource "graylog_sidecar_collector" "test" {
  name                  = %q
  node_operating_system = %q
  executable_path       = %q
%s}

data "graylog_sidecar_collector" "by_id" {
  id = graylog_sidecar_collector.test.id
}

data "graylog_sidecar_collector" "by_name" {
  name                  = graylog_sidecar_collector.test.name
  node_operating_system = graylog_sidecar_collector.test.node_operating_system
}
`, name, os, path, extra)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckSidecarCollectorDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("linux", "/usr/bin/vector", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttr(resourceName, "service_type", "exec"),
					resource.TestCheckResourceAttr(resourceName, "execute_parameters", ""),
					resource.TestCheckResourceAttr(resourceName, "default_template", ""),
					resource.TestCheckResourceAttrPair("data.graylog_sidecar_collector.by_id", "name", resourceName, "name"),
					resource.TestCheckResourceAttrPair("data.graylog_sidecar_collector.by_name", "id", resourceName, "id"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Same name and OS: the update must not conflict with the
				// collector itself.
				Config: config("linux", "/usr/local/bin/vector", ""),
				Check:  resource.TestCheckResourceAttr(resourceName, "executable_path", "/usr/local/bin/vector"),
			},
			{
				Config: config("windows", "/usr/bin/vector", `
  service_type          = "svc"
  execute_parameters    = "-c %s"
  validation_parameters = "validate -c %s"
  default_template      = "sources: {}\n"
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "node_operating_system", "windows"),
					resource.TestCheckResourceAttr(resourceName, "service_type", "svc"),
					resource.TestCheckResourceAttr(resourceName, "execute_parameters", "-c %s"),
					resource.TestCheckResourceAttr(resourceName, "validation_parameters", "validate -c %s"),
					resource.TestCheckResourceAttr(resourceName, "default_template", "sources: {}\n"),
					resource.TestCheckResourceAttr("data.graylog_sidecar_collector.by_name", "service_type", "svc"),
				),
			},
		},
	})
}

// TestAccSidecarCollectorDataSourceBuiltIn looks up the filebeat collector
// Graylog creates on first start (V20180212165000_AddDefaultCollectors).
func TestAccSidecarCollectorDataSourceBuiltIn(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + `
data "graylog_sidecar_collector" "filebeat" {
  name                  = "filebeat"
  node_operating_system = "linux"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.graylog_sidecar_collector.filebeat", "id"),
					resource.TestCheckResourceAttr("data.graylog_sidecar_collector.filebeat", "service_type", "exec"),
					resource.TestCheckResourceAttrSet("data.graylog_sidecar_collector.filebeat", "executable_path"),
				),
			},
			{
				Config: testAccProviderConfig() + `
data "graylog_sidecar_collector" "missing" {
  name                  = "no-such-collector"
  node_operating_system = "linux"
}
`,
				ExpectError: wrappedError(`No sidecar collector with name "no-such-collector" for linux exists`),
			},
		},
	})
}

// TestAccSidecarCollectorValidation checks the plan-time checks.
func TestAccSidecarCollectorValidation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + `
resource "graylog_sidecar_collector" "test" {
  name                  = "tf-acc-unused"
  node_operating_system = "linux"
  service_type          = "svc"
  executable_path       = "/usr/bin/x"
}
`,
				PlanOnly:    true,
				ExpectError: wrappedError(`service_type "svc" (Windows service) only works with node_operating_system = "windows"`),
			},
			{
				Config: testAccProviderConfig() + `
resource "graylog_sidecar_collector" "test" {
  name                  = "has space"
  node_operating_system = "linux"
  executable_path       = "/usr/bin/x"
}
`,
				PlanOnly:    true,
				ExpectError: wrappedError(`can only contain A-Z, a-z, 0-9, '_', '-' and '.'`),
			},
			{
				Config: testAccProviderConfig() + `
data "graylog_sidecar_collector" "test" {
  name = "filebeat"
}
`,
				PlanOnly:    true,
				ExpectError: wrappedError(`node_operating_system`),
			},
		},
	})
}

func testAccCheckSidecarCollectorDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_sidecar_collector" {
			continue
		}
		collector, err := testAccClient().GetSidecarCollector(context.Background(), rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("error checking sidecar collector %s was destroyed: %w", rs.Primary.ID, err)
		}
		if collector != nil {
			return fmt.Errorf("sidecar collector %s still exists in Graylog", rs.Primary.ID)
		}
	}
	return nil
}
