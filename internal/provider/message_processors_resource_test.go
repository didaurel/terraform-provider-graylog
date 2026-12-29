package provider

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

const geoIPProcessor = "org.graylog.plugins.map.geoip.processor.GeoIpProcessor"

// TestAccMessageProcessorsResource disables a processor keeping Graylog's
// order, imports, reverses the order, and checks that an incomplete or
// misspelled order is refused. The original configuration is restored
// afterwards: destroying the resource leaves Graylog's as is.
func TestAccMessageProcessorsResource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testAccPreCheck(t)
	ctx := context.Background()
	original, err := testAccClient().GetMessageProcessorsConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := testAccClient().UpdateMessageProcessorsConfig(ctx, original); err != nil {
			t.Errorf("restoring the message processors configuration: %v", err)
		}
	})
	classes := original.ClassNames()
	if len(classes) < 2 || !slices.Contains(classes, geoIPProcessor) {
		t.Fatalf("unexpected installed processors: %v", classes)
	}
	reversed := slices.Clone(classes)
	slices.Reverse(reversed)

	name := "graylog_message_processors.test"
	config := func(attributes string) string {
		return testAccProviderConfig() + fmt.Sprintf(`
resource "graylog_message_processors" "test" {
%s
}
`, attributes)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(fmt.Sprintf("  disabled_processors = [%q]", geoIPProcessor)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "default"),
					resource.TestCheckResourceAttr(name, "processor_order.#", fmt.Sprint(len(classes))),
					resource.TestCheckResourceAttr(name, "processor_order.0", classes[0]),
					resource.TestCheckResourceAttr(name, "available_processors.%", fmt.Sprint(len(classes))),
					resource.TestCheckResourceAttr(name, "disabled_processors.#", "1"),
					resource.TestCheckTypeSetElemAttr(name, "disabled_processors.*", geoIPProcessor),
				),
			},
			{ResourceName: name, ImportState: true, ImportStateId: "default", ImportStateVerify: true},
			{
				Config: config("  processor_order = " + hclList(reversed)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "processor_order.0", reversed[0]),
					resource.TestCheckResourceAttr(name, "disabled_processors.#", "0"),
				),
			},
			{
				Config:      config("  processor_order = " + hclList(reversed[:1])),
				ExpectError: wrappedError("must list every installed processor; it leaves out"),
			},
			{
				Config:      config("  processor_order = " + hclList(append(slices.Clone(reversed), "com.example.Nope"))),
				ExpectError: wrappedError("lists processors that aren't installed: `com.example.Nope`"),
			},
		},
	})
}

func hclList(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = fmt.Sprintf("%q", v)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func TestMessageProcessorsConfigFor(t *testing.T) {
	installed := []client.MessageProcessorDescriptor{{Name: "Filter", ClassName: "a.Filter"}, {Name: "Pipeline", ClassName: "b.Pipeline"}}

	config, err := messageProcessorsConfigFor(installed, []string{"b.Pipeline", "a.Filter"}, []string{"a.Filter"})
	if err != nil {
		t.Fatal(err)
	}
	if got := config.ClassNames(); !slices.Equal(got, []string{"b.Pipeline", "a.Filter"}) || config.ProcessorOrder[0].Name != "Pipeline" {
		t.Errorf("order = %+v", config.ProcessorOrder)
	}

	_, err = messageProcessorsConfigFor(installed, []string{"b.Pipeline", "x.Typo"}, []string{"y.Typo"})
	if err == nil {
		t.Fatal("no error for a wrong configuration")
	}
	for _, want := range []string{
		"processor_order lists processors that aren't installed: `x.Typo`",
		"it leaves out `a.Filter`",
		"disabled_processors lists processors that aren't installed: `y.Typo`",
		"  Filter: a.Filter\n  Pipeline: b.Pipeline",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q doesn't contain %q", err, want)
		}
	}
}
