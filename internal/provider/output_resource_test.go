package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

func TestAccOutputResource(t *testing.T) {
	resourceName := "graylog_output.test"
	title := acctest.RandomWithPrefix("tf-acc-output")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckOutputDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccOutputResourceConfig(title, "relay.example.com"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttr(resourceName, "type", "org.graylog2.outputs.GelfOutput"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "creator_user_id"),
					resource.TestCheckResourceAttrSet(resourceName, "created_at"),
				),
			},
			// ImportState
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Update (configuration, full replace) + Read — also proves
			// created_at doesn't drift after an update (see
			// UpdateOutput's doc comment on the created_at format quirk).
			{
				Config: testAccProviderConfig() + testAccOutputResourceConfig(title, "relay2.example.com"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
		},
	})
}

// testAccCheckOutputDestroy verifies every graylog_output in the test's
// final state is actually gone from Graylog, not just absent from
// Terraform state.
func testAccCheckOutputDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_output" {
			continue
		}
		output, err := testAccClient().GetOutput(context.Background(), rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("error checking output %s was destroyed: %w", rs.Primary.ID, err)
		}
		if output != nil {
			return fmt.Errorf("output %s still exists in Graylog", rs.Primary.ID)
		}
	}
	return nil
}

func testAccOutputResourceConfig(title, hostname string) string {
	return fmt.Sprintf(`
resource "graylog_output" "test" {
  title = %q
  type  = "org.graylog2.outputs.GelfOutput"

  configuration = jsonencode({
    hostname = %q
    port     = 12201
    protocol = "UDP"
  })
}
`, title, hostname)
}

// TestMapOutputToStateFiltersPadding verifies keys Graylog may echo back
// at server-side defaults (padding) are filtered out of state, unless the
// user's own configuration (the reference) has them.
func TestMapOutputToStateFiltersPadding(t *testing.T) {
	padded := &client.Output{
		ID:    "out1",
		Title: "t",
		Type:  "org.graylog2.outputs.GelfOutput",
		Configuration: map[string]interface{}{
			"hostname":      "relay.example.com",
			"port":          float64(12201),
			"protocol":      "UDP",
			"queue_size":    float64(512),
			"tls_trust_all": nil,
		},
	}

	tests := []struct {
		name      string
		reference jsontypes.Normalized
		want      string
	}{
		{
			name:      "plan or state reference",
			reference: jsontypes.NewNormalizedValue(`{"hostname":"relay.example.com"}`),
			want:      `{"hostname":"relay.example.com"}`,
		},
		{
			name:      "explicit null in reference is kept",
			reference: jsontypes.NewNormalizedValue(`{"hostname":"relay.example.com","tls_trust_all":null}`),
			want:      `{"hostname":"relay.example.com","tls_trust_all":null}`,
		},
		{
			name:      "import (no reference) keeps every non-null key",
			reference: jsontypes.NewNormalizedNull(),
			want:      `{"hostname":"relay.example.com","port":12201,"protocol":"UDP","queue_size":512}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := outputResourceModel{Configuration: tt.reference}
			if diags := (&outputResource{}).mapOutputToState(padded, &model); diags.HasError() {
				t.Fatalf("mapOutputToState: %v", diags)
			}
			if got := model.Configuration.ValueString(); got != tt.want {
				t.Errorf("configuration = %s, want %s", got, tt.want)
			}
		})
	}
}

// TestAccOutputResourceSecretConfiguration proves secret_configuration
// reaches Graylog but never Terraform state, survives an update that only
// touches configuration (it's resent every time), and is re-applied when
// secret_configuration_version is bumped. GelfOutput has no secret field
// and Graylog rejects unknown keys, so a real optional field
// (tls_trust_cert_chain) carries a dummy value to observe the round trip.
func TestAccOutputResourceSecretConfiguration(t *testing.T) {
	resourceName := "graylog_output.secret_test"
	title := acctest.RandomWithPrefix("tf-acc-output-secret")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckOutputDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccOutputResourceSecretConfig(title, "relay.example.com", "dummy-key-1", "1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "configuration", `{"hostname":"relay.example.com","port":12201,"protocol":"UDP"}`),
					resource.TestCheckNoResourceAttr(resourceName, "secret_configuration"),
					testAccCheckOutputSecretValue(resourceName, "dummy-key-1"),
					resource.TestCheckResourceAttr(resourceName, "secret_keys_set.#", "1"),
					resource.TestCheckTypeSetElemAttr(resourceName, "secret_keys_set.*", "tls_trust_cert_chain"),
					testAccCheckStateHasNoValue(resourceName, "dummy-key"),
				),
			},
			// Only configuration changes: the secret must still be there.
			{
				Config: testAccProviderConfig() + testAccOutputResourceSecretConfig(title, "relay2.example.com", "dummy-key-1", "1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckOutputSecretValue(resourceName, "dummy-key-1"),
					testAccCheckStateHasNoValue(resourceName, "dummy-key"),
				),
			},
			// Version bump: the new secret value is applied.
			{
				Config: testAccProviderConfig() + testAccOutputResourceSecretConfig(title, "relay2.example.com", "dummy-key-2", "2"),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckOutputSecretValue(resourceName, "dummy-key-2"),
					testAccCheckStateHasNoValue(resourceName, "dummy-key"),
				),
			},
		},
	})
}

// TestAccOutputResourceSecretWithoutVersion proves secret_configuration
// without secret_configuration_version is rejected at plan time.
func TestAccOutputResourceSecretWithoutVersion(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + `
resource "graylog_output" "no_version" {
  title         = "tf-acc-output-no-version"
  type          = "org.graylog2.outputs.GelfOutput"
  configuration = jsonencode({ hostname = "relay.example.com", port = 12201, protocol = "UDP" })

  secret_configuration = jsonencode({ tls_trust_cert_chain = "dummy" })
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`secret_configuration_version`),
			},
		},
	})
}

// testAccCheckOutputSecretValue verifies Graylog actually received the
// secret key, by reading the output back through the API.
func testAccCheckOutputSecretValue(resourceName, want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("%s not found in state", resourceName)
		}
		output, err := testAccClient().GetOutput(context.Background(), rs.Primary.ID)
		if err != nil {
			return err
		}
		if output == nil {
			return fmt.Errorf("output %s not found in Graylog", rs.Primary.ID)
		}
		if got := output.Configuration["tls_trust_cert_chain"]; got != want {
			return fmt.Errorf("tls_trust_cert_chain in Graylog = %v, want %q", got, want)
		}
		return nil
	}
}

// testAccCheckStateHasNoValue fails if any attribute of resourceName in
// state contains needle — the secret must never be persisted.
func testAccCheckStateHasNoValue(resourceName, needle string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("%s not found in state", resourceName)
		}
		for k, v := range rs.Primary.Attributes {
			if strings.Contains(v, needle) {
				return fmt.Errorf("state attribute %q contains the secret value", k)
			}
		}
		return nil
	}
}

func testAccOutputResourceSecretConfig(title, hostname, secret, version string) string {
	return fmt.Sprintf(`
resource "graylog_output" "secret_test" {
  title = %q
  type  = "org.graylog2.outputs.GelfOutput"

  configuration = jsonencode({
    hostname = %q
    port     = 12201
    protocol = "UDP"
  })

  secret_configuration = jsonencode({
    tls_trust_cert_chain = %q
  })
  secret_configuration_version = %q
}
`, title, hostname, secret, version)
}

// TestAccOutputResourceImportSecrets documents the import caveat: the
// imported state holds every field, secrets included, and the next apply
// narrows it down to the configuration keys.
func TestAccOutputResourceImportSecrets(t *testing.T) {
	resourceName := "graylog_output.secret_test"
	title := acctest.RandomWithPrefix("tf-acc-output-import")
	config := testAccProviderConfig() + testAccOutputResourceSecretConfig(title, "relay.example.com", "dummy-key-1", "1")
	var outputID string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckOutputDestroy,
		Steps: []resource.TestStep{
			// Output created outside Terraform, then imported: the secret
			// lands in state in clear.
			{
				PreConfig: func() {
					out, err := testAccClient().CreateOutput(context.Background(), title, "org.graylog2.outputs.GelfOutput", map[string]interface{}{
						"hostname":             "relay.example.com",
						"port":                 12201,
						"protocol":             "UDP",
						"tls_trust_cert_chain": "dummy-key-1",
					})
					if err != nil {
						t.Fatalf("creating output: %v", err)
					}
					outputID = out.ID
				},
				Config:             config,
				ResourceName:       resourceName,
				ImportState:        true,
				ImportStatePersist: true,
				ImportStateIdFunc:  func(*terraform.State) (string, error) { return outputID, nil },
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 || !strings.Contains(states[0].Attributes["configuration"], "dummy-key-1") {
						return fmt.Errorf("expected the imported configuration to contain the secret, got %v", states)
					}
					return nil
				},
			},
			// The next apply drops it from state; Graylog keeps it.
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "configuration", `{"hostname":"relay.example.com","port":12201,"protocol":"UDP"}`),
					testAccCheckStateHasNoValue(resourceName, "dummy-key"),
					testAccCheckOutputSecretValue(resourceName, "dummy-key-1"),
				),
			},
		},
	})
}
