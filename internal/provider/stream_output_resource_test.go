package provider

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccStreamOutputResource(t *testing.T) {
	resourceName := "graylog_stream_output.test"
	base := acctest.RandomWithPrefix("tf-acc-stream-output")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStreamOutputDestroy,
		Steps: []resource.TestStep{
			// Create: attach output "a"
			{
				Config: testAccProviderConfig() + testAccStreamOutputResourceConfig(base, "a"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(resourceName, "stream_id", "graylog_stream.test", "id"),
					resource.TestCheckResourceAttrPair(resourceName, "output_id", "graylog_output.a", "id"),
					testAccCheckStreamOutputID(resourceName),
					testAccCheckStreamOutputAttached("graylog_output.a", true),
				),
			},
			// Import with the composite stream_id/output_id ID
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Detached outside Terraform: refresh drops it, plan re-creates it
			{
				PreConfig:          testAccDetachStreamOutput(t, &base),
				Config:             testAccProviderConfig() + testAccStreamOutputResourceConfig(base, "a"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			// Re-attach, then switch to output "b": replace detaches "a"
			{
				Config: testAccProviderConfig() + testAccStreamOutputResourceConfig(base, "a"),
				Check:  testAccCheckStreamOutputAttached("graylog_output.a", true),
			},
			{
				Config: testAccProviderConfig() + testAccStreamOutputResourceConfig(base, "b"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(resourceName, "output_id", "graylog_output.b", "id"),
					testAccCheckStreamOutputAttached("graylog_output.a", false),
					testAccCheckStreamOutputAttached("graylog_output.b", true),
				),
			},
			// Remove the attachment, keep stream and outputs: really detached
			{
				Config: testAccProviderConfig() + testAccStreamOutputResourceConfig(base, ""),
				Check:  testAccCheckStreamOutputAttached("graylog_output.b", false),
			},
		},
	})
}

func TestAccStreamOutputResourceOutputDeleted(t *testing.T) {
	base := acctest.RandomWithPrefix("tf-acc-stream-output-del")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStreamOutputDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccStreamOutputResourceConfig(base, "a"),
				Check:  testAccCheckStreamOutputAttached("graylog_output.a", true),
			},
			// Output deleted outside Terraform: Graylog detaches it, so the
			// attachment disappears from state and the plan wants both back.
			{
				PreConfig: func() {
					out, err := testAccClient().GetOutputByTitle(context.Background(), base+"-a")
					if err != nil || out == nil {
						t.Fatalf("looking up output %s-a: %v", base, err)
					}
					if err := testAccClient().DeleteOutput(context.Background(), out.ID); err != nil {
						t.Fatalf("deleting output %s: %v", out.ID, err)
					}
				},
				Config:             testAccProviderConfig() + testAccStreamOutputResourceConfig(base, "a"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// TestAccStreamOutputResourceAlreadyAttached: Create refuses a pair that
// was attached outside Terraform; importing it works.
func TestAccStreamOutputResourceAlreadyAttached(t *testing.T) {
	resourceName := "graylog_stream_output.test"
	base := acctest.RandomWithPrefix("tf-acc-stream-output-adopt")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStreamOutputDestroy,
		Steps: []resource.TestStep{
			// Stream and outputs only
			{
				Config: testAccProviderConfig() + testAccStreamOutputResourceConfig(base, ""),
			},
			// Attached by hand, then declared: Create must fail
			{
				PreConfig: func() {
					ctx := context.Background()
					stream, err := testAccClient().GetStreamByTitle(ctx, base)
					if err != nil || stream == nil {
						t.Fatalf("looking up stream %s: %v", base, err)
					}
					out, err := testAccClient().GetOutputByTitle(ctx, base+"-a")
					if err != nil || out == nil {
						t.Fatalf("looking up output %s-a: %v", base, err)
					}
					if err := testAccClient().AttachStreamOutput(ctx, stream.ID, out.ID); err != nil {
						t.Fatalf("attaching: %v", err)
					}
				},
				Config:      testAccProviderConfig() + testAccStreamOutputResourceConfig(base, "a"),
				ExpectError: regexp.MustCompile(`already attached`),
			},
			// Import takes it over; nothing left to change afterwards
			{
				Config:             testAccProviderConfig() + testAccStreamOutputResourceConfig(base, "a"),
				ResourceName:       resourceName,
				ImportState:        true,
				ImportStatePersist: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources["graylog_stream.test"].Primary.ID + "/" +
						s.RootModule().Resources["graylog_output.a"].Primary.ID, nil
				},
			},
			{
				Config:   testAccProviderConfig() + testAccStreamOutputResourceConfig(base, "a"),
				PlanOnly: true,
			},
		},
	})
}

func TestAccStreamOutputResourceBadImportID(t *testing.T) {
	base := acctest.RandomWithPrefix("tf-acc-stream-output-imp")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccStreamOutputResourceConfig(base, "a"),
			},
			{
				ResourceName:  "graylog_stream_output.test",
				ImportState:   true,
				ImportStateId: "no-slash",
				ExpectError:   regexp.MustCompile(`stream_id/output_id`),
			},
		},
	})
}

// testAccCheckStreamOutputID checks id == "<stream_id>/<output_id>".
func testAccCheckStreamOutputID(resourceName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource not found: %s", resourceName)
		}
		a := rs.Primary.Attributes
		if want := a["stream_id"] + "/" + a["output_id"]; a["id"] != want {
			return fmt.Errorf("id = %q, want %q", a["id"], want)
		}
		return nil
	}
}

// testAccCheckStreamOutputAttached asks Graylog whether the given output
// resource is attached to graylog_stream.test.
func testAccCheckStreamOutputAttached(outputResource string, want bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		stream, ok := s.RootModule().Resources["graylog_stream.test"]
		if !ok {
			return fmt.Errorf("resource not found: graylog_stream.test")
		}
		output, ok := s.RootModule().Resources[outputResource]
		if !ok {
			return fmt.Errorf("resource not found: %s", outputResource)
		}
		ids, err := testAccClient().ListStreamOutputIDs(context.Background(), stream.Primary.ID)
		if err != nil {
			return err
		}
		if got := slices.Contains(ids, output.Primary.ID); got != want {
			return fmt.Errorf("output %s attached to stream %s = %t, want %t (attached: %v)", output.Primary.ID, stream.Primary.ID, got, want, ids)
		}
		return nil
	}
}

// testAccDetachStreamOutput detaches output "<base>-a" from stream "<base>"
// through the API, simulating a change made outside Terraform.
func testAccDetachStreamOutput(t *testing.T, base *string) func() {
	return func() {
		ctx := context.Background()
		stream, err := testAccClient().GetStreamByTitle(ctx, *base)
		if err != nil || stream == nil {
			t.Fatalf("looking up stream %s: %v", *base, err)
		}
		out, err := testAccClient().GetOutputByTitle(ctx, *base+"-a")
		if err != nil || out == nil {
			t.Fatalf("looking up output %s-a: %v", *base, err)
		}
		if err := testAccClient().DetachStreamOutput(ctx, stream.ID, out.ID); err != nil {
			t.Fatalf("detaching: %v", err)
		}
	}
}

// testAccCheckStreamOutputDestroy verifies no graylog_stream_output left in
// the final state is still attached in Graylog.
func testAccCheckStreamOutputDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_stream_output" {
			continue
		}
		a := rs.Primary.Attributes
		ids, err := testAccClient().ListStreamOutputIDs(context.Background(), a["stream_id"])
		if err != nil {
			return fmt.Errorf("error checking stream output %s was destroyed: %w", a["id"], err)
		}
		if slices.Contains(ids, a["output_id"]) {
			return fmt.Errorf("output %s is still attached to stream %s", a["output_id"], a["stream_id"])
		}
	}
	return nil
}

// testAccStreamOutputResourceConfig creates a stream and two outputs ("a"
// and "b"); attached selects which one graylog_stream_output.test attaches
// ("" for none).
func testAccStreamOutputResourceConfig(base, attached string) string {
	config := fmt.Sprintf(`
resource "graylog_index_set" "test" {
  title       = "%[1]s-index-set"
  description = "Index set used by the stream output acceptance test"

  index_prefix   = "%[1]s-index"
  shards         = 1
  replicas       = 0
  index_analyzer = "standard"

  rotation_min_lifetime = "P30D"
  rotation_max_lifetime = "P40D"
  max_number_of_indices = 20

  delete_indices_on_destroy = true
}

resource "graylog_stream" "test" {
  title = %[1]q

  index_set_id                       = graylog_index_set.test.id
  matching_type                      = "AND"
  remove_matches_from_default_stream = false
}

resource "graylog_output" "a" {
  title = "%[1]s-a"
  type  = "org.graylog2.outputs.GelfOutput"
  configuration = jsonencode({
    hostname = "relay-a.example.com"
    port     = 12201
    protocol = "UDP"
  })
}

resource "graylog_output" "b" {
  title = "%[1]s-b"
  type  = "org.graylog2.outputs.GelfOutput"
  configuration = jsonencode({
    hostname = "relay-b.example.com"
    port     = 12201
    protocol = "UDP"
  })
}
`, base)
	if attached != "" {
		config += fmt.Sprintf(`
resource "graylog_stream_output" "test" {
  stream_id = graylog_stream.test.id
  output_id = graylog_output.%s.id
}
`, attached)
	}
	return config
}
