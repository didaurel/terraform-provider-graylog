package provider

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// Drift tests: each one creates an object, changes it outside Terraform
// (as someone would in the Graylog UI) and checks that the next plan
// updates it in place and that the apply puts Graylog back in line with the
// configuration. It then deletes the object outside Terraform and checks
// that the next plan recreates it, so Read drops a vanished object from
// state instead of failing. The framework's own empty-plan check after
// each apply covers the rest: no diff is left behind.

const driftDescription = "Changed outside Terraform"

// testAccCaptureID stores the ID of resourceName, so PreConfig, which has
// no access to state, can reach the object through the API.
func testAccCaptureID(resourceName string, id *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("%s not found in state", resourceName)
		}
		*id = rs.Primary.ID
		return nil
	}
}

// testAccDriftSteps returns the three steps every drift test runs: create,
// change outside Terraform then reconcile, delete outside Terraform then
// recreate. drift makes the change; check verifies, through the API, that
// the apply undid it.
func testAccDriftSteps(t *testing.T, config, resourceName string, id *string, drift func(ctx context.Context, id string) error, check func(ctx context.Context, id string) error, del func(ctx context.Context, id string) error) []resource.TestStep {
	t.Helper()
	ctx := context.Background()
	return []resource.TestStep{
		{
			Config: config,
			Check:  testAccCaptureID(resourceName, id),
		},
		{
			PreConfig: func() {
				if err := drift(ctx, *id); err != nil {
					t.Fatalf("changing %s outside Terraform: %v", resourceName, err)
				}
			},
			Config: config,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate),
				},
			},
			Check: func(*terraform.State) error { return check(ctx, *id) },
		},
		{
			PreConfig: func() {
				if err := del(ctx, *id); err != nil {
					t.Fatalf("deleting %s outside Terraform: %v", resourceName, err)
				}
			},
			Config: config,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionCreate),
				},
			},
			Check: testAccCaptureID(resourceName, id),
		},
	}
}

func TestAccStreamResourceDrift(t *testing.T) {
	resourceName := "graylog_stream.test"
	title := acctest.RandomWithPrefix("tf-acc-stream-drift")
	var id string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStreamDestroy,
		Steps: testAccDriftSteps(t,
			testAccProviderConfig()+testAccStreamResourceConfig(title, "Created by an acceptance test", true),
			resourceName, &id,
			func(ctx context.Context, id string) error {
				c := testAccClient()
				s, err := c.GetStream(ctx, id)
				if err != nil {
					return err
				}
				s.Description = driftDescription
				if _, err := c.UpdateStream(ctx, id, s); err != nil {
					return err
				}
				return c.PauseStream(ctx, id)
			},
			func(ctx context.Context, id string) error {
				s, err := testAccClient().GetStream(ctx, id)
				switch {
				case err != nil:
					return err
				case s.Description != "Created by an acceptance test":
					return fmt.Errorf("description = %q after apply, want the configured one", s.Description)
				case s.Disabled:
					return fmt.Errorf("stream still paused after apply, want it resumed (enabled = true)")
				}
				return nil
			},
			testAccClient().DeleteStream,
		),
	})
}

func TestAccIndexSetResourceDrift(t *testing.T) {
	resourceName := "graylog_index_set.test"
	title := acctest.RandomWithPrefix("tf-acc-index-set-drift")
	prefix := acctest.RandomWithPrefix("tf-acc-drift")
	var id string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckIndexSetDestroy,
		Steps: testAccDriftSteps(t,
			testAccProviderConfig()+testAccIndexSetResourceConfig(title, prefix, "Created by an acceptance test", 20),
			resourceName, &id,
			func(ctx context.Context, id string) error {
				c := testAccClient()
				is, err := c.GetIndexSet(ctx, id)
				if err != nil {
					return err
				}
				is.Description = driftDescription
				is.RetentionStrategy.MaxNumberOfIndices = 5
				_, err = c.UpdateIndexSet(ctx, id, is)
				return err
			},
			func(ctx context.Context, id string) error {
				is, err := testAccClient().GetIndexSet(ctx, id)
				switch {
				case err != nil:
					return err
				case is.Description != "Created by an acceptance test":
					return fmt.Errorf("description = %q after apply, want the configured one", is.Description)
				case is.RetentionStrategy.MaxNumberOfIndices != 20:
					return fmt.Errorf("max_number_of_indices = %d after apply, want 20", is.RetentionStrategy.MaxNumberOfIndices)
				}
				return nil
			},
			func(ctx context.Context, id string) error {
				return testAccClient().DeleteIndexSet(ctx, id, true)
			},
		),
	})
}

func TestAccPipelineResourceDrift(t *testing.T) {
	resourceName := "graylog_pipeline.test"
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_pipeline_drift"), "-", "_")
	var id string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckPipelineDestroy,
		Steps: testAccDriftSteps(t,
			testAccProviderConfig()+testAccPipelineResourceConfig(name, "Created by an acceptance test"),
			resourceName, &id,
			func(ctx context.Context, id string) error {
				c := testAccClient()
				p, err := c.GetPipeline(ctx, id)
				if err != nil {
					return err
				}
				d := driftDescription
				p.Description = &d
				p.Source = fmt.Sprintf("pipeline %q\nstage 0 match either\nstage 1 match all\nend", name)
				_, err = c.UpdatePipeline(ctx, id, p)
				return err
			},
			func(ctx context.Context, id string) error {
				p, err := testAccClient().GetPipeline(ctx, id)
				switch {
				case err != nil:
					return err
				case p.Description == nil || *p.Description != "Created by an acceptance test":
					return fmt.Errorf("description = %v after apply, want the configured one", p.Description)
				case strings.Contains(p.Source, "stage 1"):
					return fmt.Errorf("source still has the stage added outside Terraform: %q", p.Source)
				}
				return nil
			},
			testAccClient().DeletePipeline,
		),
	})
}

func TestAccLookupCacheResourceDrift(t *testing.T) {
	resourceName := "graylog_lookup_cache.test"
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_cache_drift"), "-", "_")
	var id string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLookupCacheDestroy,
		Steps: testAccDriftSteps(t,
			testAccProviderConfig()+testAccLookupCacheResourceConfig(name, 1000),
			resourceName, &id,
			func(ctx context.Context, id string) error {
				c := testAccClient()
				cache, err := c.GetCache(ctx, id)
				if err != nil {
					return err
				}
				cache.Description = driftDescription
				cache.Config["max_size"] = 5000
				_, err = c.UpdateCache(ctx, id, cache)
				return err
			},
			func(ctx context.Context, id string) error {
				cache, err := testAccClient().GetCache(ctx, id)
				switch {
				case err != nil:
					return err
				case cache.Description != "Created by an acceptance test":
					return fmt.Errorf("description = %q after apply, want the configured one", cache.Description)
				case fmt.Sprint(cache.Config["max_size"]) != "1000":
					return fmt.Errorf("max_size = %v after apply, want 1000", cache.Config["max_size"])
				}
				return nil
			},
			testAccClient().DeleteCache,
		),
	})
}

func TestAccLookupDataAdapterResourceDrift(t *testing.T) {
	resourceName := "graylog_lookup_data_adapter.test"
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_adapter_drift"), "-", "_")
	path := "/tmp/" + name + ".csv"
	var id string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLookupDataAdapterDestroy,
		Steps: testAccDriftSteps(t,
			testAccProviderConfig()+testAccLookupDataAdapterResourceConfig(name, path),
			resourceName, &id,
			func(ctx context.Context, id string) error {
				c := testAccClient()
				a, err := c.GetDataAdapter(ctx, id)
				if err != nil {
					return err
				}
				a.Description = driftDescription
				a.Config["path"] = "/tmp/changed-outside-terraform.csv"
				_, err = c.UpdateDataAdapter(ctx, id, a)
				return err
			},
			func(ctx context.Context, id string) error {
				a, err := testAccClient().GetDataAdapter(ctx, id)
				switch {
				case err != nil:
					return err
				case a.Description != "Created by an acceptance test":
					return fmt.Errorf("description = %q after apply, want the configured one", a.Description)
				case a.Config["path"] != path:
					return fmt.Errorf("path = %v after apply, want %q", a.Config["path"], path)
				}
				return nil
			},
			testAccClient().DeleteDataAdapter,
		),
	})
}

func TestAccLookupTableResourceDrift(t *testing.T) {
	resourceName := "graylog_lookup_table.test"
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_lookup_table_drift"), "-", "_")
	var id string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLookupTableDestroy,
		Steps: testAccDriftSteps(t,
			testAccProviderConfig()+testAccLookupTableResourceConfig(name, "Created by an acceptance test"),
			resourceName, &id,
			func(ctx context.Context, id string) error {
				c := testAccClient()
				table, err := c.GetLookupTable(ctx, id)
				if err != nil {
					return err
				}
				table.Description = driftDescription
				table.DefaultSingleValue = "fallback"
				table.DefaultSingleValueType = "STRING"
				_, err = c.UpdateLookupTable(ctx, id, table)
				return err
			},
			func(ctx context.Context, id string) error {
				table, err := testAccClient().GetLookupTable(ctx, id)
				switch {
				case err != nil:
					return err
				case table.Description != "Created by an acceptance test":
					return fmt.Errorf("description = %q after apply, want the configured one", table.Description)
				case table.DefaultSingleValueType != "NULL":
					return fmt.Errorf("default_single_value_type = %q after apply, want NULL", table.DefaultSingleValueType)
				}
				return nil
			},
			testAccClient().DeleteLookupTable,
		),
	})
}
