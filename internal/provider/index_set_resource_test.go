package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccIndexSetResource(t *testing.T) {
	resourceName := "graylog_index_set.test"
	title := acctest.RandomWithPrefix("tf-acc-index-set")
	prefix := acctest.RandomWithPrefix("tf-acc-index")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckIndexSetDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccIndexSetResourceConfig(title, prefix, "Created by an acceptance test", 20),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttr(resourceName, "index_prefix", prefix),
					resource.TestCheckResourceAttr(resourceName, "description", "Created by an acceptance test"),
					resource.TestCheckResourceAttr(resourceName, "max_number_of_indices", "20"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "writable"),
				),
			},
			// ImportState — delete_indices_on_destroy is Terraform-only,
			// Graylog never returns it, so it can't be verified post-import
			// (same category as graylog_user's write-only "password").
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"delete_indices_on_destroy"},
			},
			// Update + Read (max_number_of_indices is one of the few fields
			// that doesn't force replacement — index_prefix does, see schema)
			{
				Config: testAccProviderConfig() + testAccIndexSetResourceConfig(title, prefix, "Updated description", 10),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "description", "Updated description"),
					resource.TestCheckResourceAttr(resourceName, "max_number_of_indices", "10"),
				),
			},
		},
	})
}

// TestAccIndexSetResourceStrategies goes through every rotation strategy
// in place, then back to the defaults, checking each strategy's
// attributes read back and the others stay null. Retention stays
// "delete": the graylog.conf Graylog ships (used by CI) sets
// disabled_retention_strategies = none,close — see
// TestAccIndexSetResourceDisabledRetention. The request bodies for close
// and none are covered by internal/client's TestCreateIndexSetStrategyBodies.
func TestAccIndexSetResourceStrategies(t *testing.T) {
	resourceName := "graylog_index_set.test"
	dataSourceName := "data.graylog_index_set.test"
	title := acctest.RandomWithPrefix("tf-acc-index-set-strategies")
	prefix := acctest.RandomWithPrefix("tf-acc-strategies")
	config := func(strategies string) string {
		return testAccProviderConfig() + testAccIndexSetStrategiesConfig(title, prefix, strategies)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckIndexSetDestroy,
		Steps: []resource.TestStep{
			{
				Config: config(`
  rotation_strategy  = "count"
  rotation_max_docs  = 1000000
  retention_strategy = "delete"
  max_number_of_indices = 5
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "rotation_strategy", "count"),
					resource.TestCheckResourceAttr(resourceName, "rotation_max_docs", "1000000"),
					resource.TestCheckNoResourceAttr(resourceName, "rotation_min_lifetime"),
					resource.TestCheckNoResourceAttr(resourceName, "rotation_max_lifetime"),
					resource.TestCheckResourceAttr(resourceName, "rotate_empty_index_set", "false"),
					resource.TestCheckResourceAttr(resourceName, "retention_strategy", "delete"),
					resource.TestCheckResourceAttr(resourceName, "max_number_of_indices", "5"),
					resource.TestCheckResourceAttr(dataSourceName, "rotation_strategy", "count"),
					resource.TestCheckResourceAttr(dataSourceName, "rotation_max_docs", "1000000"),
					resource.TestCheckNoResourceAttr(dataSourceName, "rotation_min_lifetime"),
					resource.TestCheckResourceAttr(dataSourceName, "retention_strategy", "delete"),
					resource.TestCheckNoResourceAttr(resourceName, "data_tiering.type"),
					resource.TestCheckNoResourceAttr(dataSourceName, "data_tiering.type"),
				),
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"delete_indices_on_destroy"},
			},
			{
				Config: config(`
  rotation_strategy      = "time"
  rotation_period        = "P1D"
  rotation_max_period    = "P2D"
  rotate_empty_index_set = true
  retention_strategy     = "delete"
  max_number_of_indices  = 5
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "rotation_strategy", "time"),
					resource.TestCheckResourceAttr(resourceName, "rotation_period", "P1D"),
					resource.TestCheckResourceAttr(resourceName, "rotation_max_period", "P2D"),
					resource.TestCheckResourceAttr(resourceName, "rotate_empty_index_set", "true"),
					resource.TestCheckNoResourceAttr(resourceName, "rotation_max_docs"),
					resource.TestCheckResourceAttr(resourceName, "retention_strategy", "delete"),
				),
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"delete_indices_on_destroy"},
			},
			{
				Config: config(`
  rotation_strategy     = "size"
  rotation_max_size     = 1073741824
  retention_strategy    = "delete"
  max_number_of_indices = 5
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "rotation_strategy", "size"),
					resource.TestCheckResourceAttr(resourceName, "rotation_max_size", "1073741824"),
					resource.TestCheckNoResourceAttr(resourceName, "rotation_period"),
					resource.TestCheckNoResourceAttr(resourceName, "rotation_max_period"),
					resource.TestCheckResourceAttr(resourceName, "rotate_empty_index_set", "false"),
					resource.TestCheckResourceAttr(resourceName, "retention_strategy", "delete"),
				),
			},
			// Back to a configuration without rotation_strategy or
			// retention_strategy, as written before they existed.
			{
				Config: config(`
  rotation_min_lifetime = "P30D"
  rotation_max_lifetime = "P40D"
  max_number_of_indices = 20
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "rotation_strategy", "time-size-optimizing"),
					resource.TestCheckResourceAttr(resourceName, "rotation_min_lifetime", "P30D"),
					resource.TestCheckResourceAttr(resourceName, "rotation_max_lifetime", "P40D"),
					resource.TestCheckNoResourceAttr(resourceName, "rotation_max_size"),
					resource.TestCheckResourceAttr(resourceName, "retention_strategy", "delete"),
					resource.TestCheckResourceAttr(resourceName, "max_number_of_indices", "20"),
				),
			},
		},
	})
}

// TestAccIndexSetResourceDataTiering creates a data tiering index set,
// switches it to legacy rotation and back, checking use_legacy_rotation
// round-trips both ways through Graylog and the strategy attributes are
// null whenever data tiering is on.
func TestAccIndexSetResourceDataTiering(t *testing.T) {
	resourceName := "graylog_index_set.test"
	dataSourceName := "data.graylog_index_set.test"
	title := acctest.RandomWithPrefix("tf-acc-index-set-tiering")
	prefix := acctest.RandomWithPrefix("tf-acc-tiering")
	config := func(strategies string) string {
		return testAccProviderConfig() + testAccIndexSetStrategiesConfig(title, prefix, strategies)
	}
	tieringChecks := func(min, max string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(resourceName, "data_tiering.type", "hot_only"),
			resource.TestCheckResourceAttr(resourceName, "data_tiering.index_lifetime_min", min),
			resource.TestCheckResourceAttr(resourceName, "data_tiering.index_lifetime_max", max),
			resource.TestCheckNoResourceAttr(resourceName, "rotation_strategy"),
			resource.TestCheckNoResourceAttr(resourceName, "rotation_min_lifetime"),
			resource.TestCheckNoResourceAttr(resourceName, "rotate_empty_index_set"),
			resource.TestCheckNoResourceAttr(resourceName, "retention_strategy"),
			resource.TestCheckNoResourceAttr(resourceName, "max_number_of_indices"),
			resource.TestCheckResourceAttr(dataSourceName, "data_tiering.type", "hot_only"),
			resource.TestCheckResourceAttr(dataSourceName, "data_tiering.index_lifetime_min", min),
			resource.TestCheckNoResourceAttr(dataSourceName, "rotation_strategy"),
			func(s *terraform.State) error {
				is, err := testAccClient().GetIndexSet(context.Background(), s.RootModule().Resources[resourceName].Primary.ID)
				switch {
				case err != nil:
					return err
				case is == nil || !is.UsesDataTiering():
					return fmt.Errorf("index set does not use data tiering in Graylog: %+v", is)
				}
				return nil
			},
		)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckIndexSetDestroy,
		Steps: []resource.TestStep{
			{
				Config: config(`
  data_tiering = {
    index_lifetime_min = "P30D"
    index_lifetime_max = "P40D"
  }
`),
				Check: tieringChecks("P30D", "P40D"),
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"delete_indices_on_destroy"},
			},
			{
				Config: config(`
  rotation_min_lifetime = "P30D"
  rotation_max_lifetime = "P40D"
  max_number_of_indices = 20
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "data_tiering.type"),
					resource.TestCheckResourceAttr(resourceName, "rotation_strategy", "time-size-optimizing"),
					resource.TestCheckResourceAttr(resourceName, "rotate_empty_index_set", "false"),
					resource.TestCheckResourceAttr(resourceName, "retention_strategy", "delete"),
					resource.TestCheckResourceAttr(resourceName, "max_number_of_indices", "20"),
					func(s *terraform.State) error {
						is, err := testAccClient().GetIndexSet(context.Background(), s.RootModule().Resources[resourceName].Primary.ID)
						switch {
						case err != nil:
							return err
						case is == nil || is.UsesDataTiering():
							return fmt.Errorf("index set still uses data tiering in Graylog: %+v", is)
						}
						return nil
					},
				),
			},
			{
				Config: config(`
  data_tiering = {
    type               = "hot_only"
    index_lifetime_min = "P20D"
    index_lifetime_max = "P30D"
  }
`),
				Check: tieringChecks("P20D", "P30D"),
			},
		},
	})
}

// TestAccIndexSetResourceDisabledRetention checks a retention strategy
// disabled in graylog.conf gets an error that says so: Graylog's own 400
// only says "retentionStrategyConfig". Relies on the graylog.conf Graylog
// ships, which disables "close" (see TestAccIndexSetResourceStrategies).
func TestAccIndexSetResourceDisabledRetention(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckIndexSetDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccIndexSetStrategiesConfig(
					acctest.RandomWithPrefix("tf-acc-index-set-close"), acctest.RandomWithPrefix("tf-acc-close"), `
  rotation_min_lifetime = "P30D"
  rotation_max_lifetime = "P40D"
  retention_strategy    = "close"
  max_number_of_indices = 5
`),
				ExpectError: wrappedError(`retention_strategy "close" is most likely listed in disabled_retention_strategies`),
			},
		},
	})
}

// TestAccIndexSetResourceStrategyValidation checks the plan-time
// rotation attribute checks, before anything reaches Graylog.
func TestAccIndexSetResourceStrategyValidation(t *testing.T) {
	config := func(strategies string) string {
		return testAccProviderConfig() + testAccIndexSetStrategiesConfig("tf-acc-unused", "tf-acc-unused", strategies)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(`
  rotation_strategy     = "count"
  max_number_of_indices = 5
`),
				PlanOnly:    true,
				ExpectError: wrappedError(`rotation_max_docs is required when rotation_strategy is "count"`),
			},
			{
				Config: config(`
  rotation_strategy     = "size"
  rotation_max_size     = 1024
  rotation_min_lifetime = "P30D"
  max_number_of_indices = 5
`),
				PlanOnly:    true,
				ExpectError: wrappedError(`rotation_min_lifetime only applies to rotation_strategy "time-size-optimizing", not "size"`),
			},
			{
				Config: config(`
  rotation_max_lifetime = "P40D"
  max_number_of_indices = 5
`),
				PlanOnly:    true,
				ExpectError: wrappedError(`rotation_min_lifetime is required when rotation_strategy is "time-size-optimizing"`),
			},
			{
				Config: config(`
  rotation_min_lifetime = "P30D"
  rotation_max_lifetime = "P40D"
`),
				PlanOnly:    true,
				ExpectError: wrappedError(`max_number_of_indices is required unless data_tiering is set`),
			},
			{
				Config: config(`
  max_number_of_indices = 5
  data_tiering = {
    index_lifetime_min = "P30D"
    index_lifetime_max = "P40D"
  }
`),
				PlanOnly:    true,
				ExpectError: wrappedError(`max_number_of_indices cannot be set together with data_tiering`),
			},
		},
	})
}

// testAccCheckIndexSetDestroy verifies every graylog_index_set in the
// test's final state is actually gone from Graylog, not just absent from
// Terraform state.
func testAccCheckIndexSetDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_index_set" {
			continue
		}
		indexSet, err := testAccClient().GetIndexSet(context.Background(), rs.Primary.Attributes["id"])
		if err != nil {
			return fmt.Errorf("error checking index set %s was destroyed: %w", rs.Primary.Attributes["id"], err)
		}
		if indexSet != nil {
			return fmt.Errorf("index set %s still exists in Graylog", rs.Primary.Attributes["id"])
		}
	}
	return nil
}

func testAccIndexSetResourceConfig(title, prefix, description string, maxNumberOfIndices int) string {
	return fmt.Sprintf(`
resource "graylog_index_set" "test" {
  title       = %q
  description = %q

  index_prefix   = %q
  shards         = 1
  replicas       = 0
  index_analyzer = "standard"

  rotation_min_lifetime = "P30D"
  rotation_max_lifetime = "P40D"
  max_number_of_indices = %d

  # Keeps the test fully self-cleaning (defaults to false otherwise)
  delete_indices_on_destroy = true
}
`, title, description, prefix, maxNumberOfIndices)
}

// testAccIndexSetStrategiesConfig is an index set with the given
// rotation/retention attributes, plus a data source reading it by id.
func testAccIndexSetStrategiesConfig(title, prefix, strategies string) string {
	return fmt.Sprintf(`
resource "graylog_index_set" "test" {
  title          = %q
  index_prefix   = %q
  shards         = 1
  replicas       = 0
  index_analyzer = "standard"
%s
  delete_indices_on_destroy = true
}

data "graylog_index_set" "test" {
  id = graylog_index_set.test.id
}
`, title, prefix, strategies)
}
