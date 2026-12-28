package provider

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccIndexSetTemplateResource(t *testing.T) {
	resourceName := "graylog_index_set_template.test"
	title := acctest.RandomWithPrefix("tf-acc-index-set-template")
	config := func(settings string) string {
		return testAccProviderConfig() + fmt.Sprintf(`
resource "graylog_index_set_template" "test" {
  title          = %q
  shards         = 1
  replicas       = 0
  index_analyzer = "standard"
%s}
`, title, settings)
	}

	tfresource.Test(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckIndexSetTemplateDestroy,
		Steps: []tfresource.TestStep{
			{
				Config: config(`
  description           = "Created by an acceptance test"
  rotation_strategy     = "count"
  rotation_max_docs     = 1000000
  max_number_of_indices = 5
`),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttrSet(resourceName, "id"),
					tfresource.TestCheckResourceAttr(resourceName, "title", title),
					tfresource.TestCheckResourceAttr(resourceName, "description", "Created by an acceptance test"),
					tfresource.TestCheckResourceAttr(resourceName, "default", "false"),
					tfresource.TestCheckResourceAttr(resourceName, "rotation_strategy", "count"),
					tfresource.TestCheckResourceAttr(resourceName, "rotation_max_docs", "1000000"),
					tfresource.TestCheckResourceAttr(resourceName, "retention_strategy", "delete"),
					tfresource.TestCheckResourceAttr(resourceName, "max_number_of_indices", "5"),
					tfresource.TestCheckNoResourceAttr(resourceName, "data_tiering.type"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: config(`
  data_tiering = {
    index_lifetime_min = "P5D"
    index_lifetime_max = "P7D"
  }
`),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr(resourceName, "description", ""),
					tfresource.TestCheckResourceAttr(resourceName, "data_tiering.type", "hot_only"),
					tfresource.TestCheckResourceAttr(resourceName, "data_tiering.index_lifetime_min", "P5D"),
					tfresource.TestCheckResourceAttr(resourceName, "data_tiering.index_lifetime_max", "P7D"),
					tfresource.TestCheckNoResourceAttr(resourceName, "rotation_strategy"),
					tfresource.TestCheckNoResourceAttr(resourceName, "max_number_of_indices"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: config(`
  rotation_min_lifetime = "P30D"
  rotation_max_lifetime = "P40D"
  max_number_of_indices = 20
`),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr(resourceName, "rotation_strategy", "time-size-optimizing"),
					tfresource.TestCheckResourceAttr(resourceName, "rotation_min_lifetime", "P30D"),
					tfresource.TestCheckNoResourceAttr(resourceName, "data_tiering.type"),
				),
			},
		},
	})
}

func testAccCheckIndexSetTemplateDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_index_set_template" {
			continue
		}
		template, err := testAccClient().GetIndexSetTemplate(context.Background(), rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("error checking index set template %s was destroyed: %w", rs.Primary.ID, err)
		}
		if template != nil {
			return fmt.Errorf("index set template %s still exists in Graylog", rs.Primary.ID)
		}
	}
	return nil
}

func TestIndexSetTemplateDeleteHint(t *testing.T) {
	isDefault := errors.New(`API error 500: {"type":"ApiError","message":"Template T <t1> is set as default and cannot be deleted"}`)
	if got := indexSetTemplateDeleteHint(isDefault); !strings.Contains(got, "Make another template the default") {
		t.Errorf("hint = %q", got)
	}
	if got := indexSetTemplateDeleteHint(errors.New("API error 500: boom")); got != "" {
		t.Errorf("hint for an unrelated error = %q, want none", got)
	}
}

// TestIndexSetTemplateFromPlanAndBack builds a request from a plan, then
// maps a template built from it back, through the resource schema.
func TestIndexSetTemplateFromPlanAndBack(t *testing.T) {
	ctx := context.Background()
	plan := indexSetTemplateResourceModel{
		ID: types.StringValue("t1"), Title: types.StringValue("T"), Description: types.StringValue("d"),
		Shards: types.Int64Value(2), Replicas: types.Int64Value(1), IndexAnalyzer: types.StringValue("standard"),
		Default: types.BoolValue(false), indexSetStrategyModel: nullStrategies(),
	}
	tieringOnly(&plan.indexSetStrategyModel)

	template, err := indexSetTemplateFromPlan(ctx, plan)
	if err != nil {
		t.Fatal(err)
	}
	cfg := template.IndexSetConfig
	if template.Title != "T" || template.Description != "d" || cfg.Shards != 2 || cfg.Replicas != 1 || cfg.IndexAnalyzer != "standard" ||
		!cfg.UsesDataTiering() || cfg.DataTiering.IndexLifetimeMax != "P40D" || cfg.RotationStrategy != nil {
		t.Errorf("request = %+v", template)
	}

	template.ID = "t1"
	var got indexSetTemplateResourceModel
	mapIndexSetTemplateToState(template, &got)
	if !reflect.DeepEqual(got, plan) {
		t.Errorf("mapped back:\n got %+v\nwant %+v", got, plan)
	}

	var rs resource.SchemaResponse
	NewIndexSetTemplateResource().Schema(ctx, resource.SchemaRequest{}, &rs)
	state := tfsdk.State{Schema: rs.Schema}
	if diags := state.Set(ctx, got); diags.HasError() {
		t.Fatal(diags)
	}
	var out indexSetTemplateResourceModel
	if diags := state.Get(ctx, &out); diags.HasError() {
		t.Fatal(diags)
	}
	if !reflect.DeepEqual(out, got) {
		t.Errorf("state round-trip:\n got %+v\nwant %+v", out, got)
	}
}
