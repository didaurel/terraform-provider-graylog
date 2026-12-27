package provider

import (
	"context"
	"fmt"
	"math/rand"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccExtractorResource(t *testing.T) {
	resourceName := "graylog_extractor.test"
	base := acctest.RandomWithPrefix("tf-acc-extractor")
	port := 20000 + rand.Intn(10000)
	title := base
	updatedTitle := base + "-updated"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckExtractorDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccExtractorResourceConfig(base, title, port),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttr(resourceName, "type", "regex"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "input_id"),
				),
			},
			// ImportState — composite ID (input_id/extractor_id), see
			// extractor_resource.go's ImportState.
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testAccExtractorImportStateIDFunc(resourceName),
			},
			// Update + Read
			{
				Config: testAccProviderConfig() + testAccExtractorResourceConfig(base, updatedTitle, port),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", updatedTitle),
				),
			},
		},
	})
}

// testAccExtractorImportStateIDFunc builds the "input_id/extractor_id"
// composite import ID from the previous step's state.
func testAccExtractorImportStateIDFunc(resourceName string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return "", fmt.Errorf("resource not found: %s", resourceName)
		}
		return fmt.Sprintf("%s/%s", rs.Primary.Attributes["input_id"], rs.Primary.Attributes["id"]), nil
	}
}

// testAccCheckExtractorDestroy verifies every graylog_extractor in the
// test's final state is actually gone from Graylog, not just absent from
// Terraform state.
func testAccCheckExtractorDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_extractor" {
			continue
		}
		extractor, err := testAccClient().GetExtractor(context.Background(), rs.Primary.Attributes["input_id"], rs.Primary.Attributes["id"])
		if err != nil {
			return fmt.Errorf("error checking extractor %s was destroyed: %w", rs.Primary.Attributes["id"], err)
		}
		if extractor != nil {
			return fmt.Errorf("extractor %s still exists in Graylog", rs.Primary.Attributes["id"])
		}
	}
	return nil
}

func testAccExtractorResourceConfig(base, title string, port int) string {
	return fmt.Sprintf(`
resource "graylog_input" "test" {
  title = "%[1]s-input"
  type  = "org.graylog2.inputs.gelf.http.GELFHttpInput"

  configuration = jsonencode({
    bind_address     = "0.0.0.0"
    port             = %[3]d
    recv_buffer_size = 262144
  })
}

resource "graylog_extractor" "test" {
  input_id = graylog_input.test.id

  title           = %[2]q
  type            = "regex"
  cursor_strategy = "copy"
  source_field    = "message"
  target_field    = "extracted"

  configuration = jsonencode({
    regex_value = "(\\d+)"
  })

  condition_type = "none"
}
`, base, title, port)
}

func TestExtractorBuildWriteRequest(t *testing.T) {
	plan := func(configuration, converters jsontypes.Normalized) *extractorResourceModel {
		return &extractorResourceModel{
			Title:          types.StringValue("split host"),
			Type:           types.StringValue("split_and_index"),
			CursorStrategy: types.StringValue("copy"),
			SourceField:    types.StringValue("message"),
			TargetField:    types.StringValue("host"),
			Configuration:  configuration,
			Converters:     converters,
			ConditionType:  types.StringValue("string"),
			ConditionValue: types.StringValue("host="),
		}
	}
	r := &extractorResource{}

	t.Run("all fields", func(t *testing.T) {
		got, diags := r.buildWriteRequest(plan(
			jsontypes.NewNormalizedValue(`{"split_by":" ","index":1}`),
			jsontypes.NewNormalizedValue(`[{"type":"lowercase","config":{}}]`),
		))
		if diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if got.Title != "split host" || got.ExtractorType != "split_and_index" || got.CursorStrategy != "copy" ||
			got.SourceField != "message" || got.TargetField != "host" ||
			got.ConditionType != "string" || got.ConditionValue != "host=" {
			t.Errorf("scalar fields not copied: %#v", got)
		}
		if want := map[string]interface{}{"split_by": " ", "index": float64(1)}; !reflect.DeepEqual(got.ExtractorConfig, want) {
			t.Errorf("ExtractorConfig = %#v, want %#v", got.ExtractorConfig, want)
		}
		wantConverters := []map[string]interface{}{{"type": "lowercase", "config": map[string]interface{}{}}}
		if !reflect.DeepEqual(got.Converters, wantConverters) {
			t.Errorf("Converters = %#v, want %#v", got.Converters, wantConverters)
		}
	})

	// No converters is sent as [] rather than null, null or "" alike.
	for name, converters := range map[string]jsontypes.Normalized{
		"null converters":  jsontypes.NewNormalizedNull(),
		"empty converters": jsontypes.NewNormalizedValue(""),
	} {
		t.Run(name, func(t *testing.T) {
			got, diags := r.buildWriteRequest(plan(jsontypes.NewNormalizedValue(`{}`), converters))
			if diags.HasError() {
				t.Fatalf("unexpected diags: %v", diags)
			}
			if got.Converters == nil || len(got.Converters) != 0 {
				t.Errorf("Converters = %#v, want an empty non-nil slice", got.Converters)
			}
		})
	}

	for name, tc := range map[string]struct {
		configuration, converters jsontypes.Normalized
		summary                   string
	}{
		"configuration not an object": {jsontypes.NewNormalizedValue(`[1]`), jsontypes.NewNormalizedNull(), "Invalid configuration"},
		"configuration JSON null":     {jsontypes.NewNormalizedValue(`null`), jsontypes.NewNormalizedNull(), "Invalid configuration"},
		"converters not an array":     {jsontypes.NewNormalizedValue(`{}`), jsontypes.NewNormalizedValue(`{"type":"lowercase"}`), "Invalid converters"},
		"converters JSON null":        {jsontypes.NewNormalizedValue(`{}`), jsontypes.NewNormalizedValue(`null`), "Invalid converters"},
	} {
		t.Run(name, func(t *testing.T) {
			got, diags := r.buildWriteRequest(plan(tc.configuration, tc.converters))
			if got != nil || !diags.HasError() {
				t.Fatalf("got %#v, %v; want nil and an error", got, diags)
			}
			if s := diags[0].Summary(); s != tc.summary {
				t.Errorf("summary = %q, want %q", s, tc.summary)
			}
		})
	}
}
