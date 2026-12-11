package provider

import (
	"context"
	"fmt"
	"math/rand"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccInputResource(t *testing.T) {
	resourceName := "graylog_input.test"
	title := acctest.RandomWithPrefix("tf-acc-input")
	port := 20000 + rand.Intn(10000)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckInputDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccInputResourceConfig(title, port),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttr(resourceName, "type", "org.graylog2.inputs.gelf.http.GELFHttpInput"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
			// ImportState
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Update + Read
			{
				Config: testAccProviderConfig() + testAccInputResourceConfig(title, port+1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
		},
	})
}

// TestAccInputResourceWithSecretField proves the fix for Graylog's
// encrypted-field representation (see mapInputToState/
// preserveEncryptedConfigValues): without it, a GELF TCP input with
// tls_key_password set would show a non-empty plan on every single
// refresh, since Graylog never returns the plaintext (and the encrypted
// blob's salt changes on every re-encryption, confirmed empirically
// against this exact input type). ExpectEmptyPlan is the actual proof —
// a resource.TestCheckResourceAttr on "configuration" can't usefully
// assert "no diff" the way a plan check can.
func TestAccInputResourceWithSecretField(t *testing.T) {
	resourceName := "graylog_input.secret_test"
	title := acctest.RandomWithPrefix("tf-acc-input-secret")
	port := 20000 + rand.Intn(10000)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckInputDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccInputResourceWithSecretConfig(title, port),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

func testAccInputResourceWithSecretConfig(title string, port int) string {
	return fmt.Sprintf(`
resource "graylog_input" "secret_test" {
  title = %q
  type  = "org.graylog2.inputs.gelf.tcp.GELFTCPInput"

  configuration = jsonencode({
    bind_address     = "0.0.0.0"
    port             = %d
    tls_enable       = true
    tls_cert_file    = "/etc/graylog/cert.pem"
    tls_key_file     = "/etc/graylog/key.pem"
    tls_key_password = "tf-acc-test-secret-password"
  })
}
`, title, port)
}

// TestPreserveEncryptedConfigValues is a plain unit test (no API/Terraform
// involved) for the helper mapInputToState relies on. Covers both of
// Graylog's encrypted-field shapes (confirmed empirically to differ by
// endpoint: {"encrypted_value",...} from the list endpoint, {"is_set":true}
// from the single-object endpoint CreateInput/Read actually use), a
// non-secret key being left as the API returned it, and a secret key with
// nothing to fall back to (e.g. right after import) also left as-is.
func TestPreserveEncryptedConfigValues(t *testing.T) {
	apiAttributes := map[string]interface{}{
		"bind_address": "0.0.0.0",
		"tls_key_password": map[string]interface{}{
			"is_set": true,
		},
		"tls_client_cert_password": map[string]interface{}{
			"encrypted_value": "other-ciphertext",
			"salt":            "othersalt",
		},
	}
	currentConfig := map[string]interface{}{
		"bind_address":     "127.0.0.1", // intentionally different; should be ignored
		"tls_key_password": "the-real-password",
		// tls_client_cert_password deliberately absent, simulating import
	}

	got := preserveEncryptedConfigValues(apiAttributes, currentConfig)

	want := map[string]interface{}{
		"bind_address":     "0.0.0.0",           // non-secret: API's value wins
		"tls_key_password": "the-real-password", // secret ("is_set" shape): fall back to current config
		"tls_client_cert_password": map[string]interface{}{ // secret ("encrypted_value" shape) with no fallback: left as-is
			"encrypted_value": "other-ciphertext",
			"salt":            "othersalt",
		},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("preserveEncryptedConfigValues() = %#v, want %#v", got, want)
	}
}

// testAccCheckInputDestroy verifies every graylog_input in the test's
// final state is actually gone from Graylog, not just absent from
// Terraform state.
func testAccCheckInputDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_input" {
			continue
		}
		input, err := testAccClient().GetInput(context.Background(), rs.Primary.Attributes["id"])
		if err != nil {
			return fmt.Errorf("error checking input %s was destroyed: %w", rs.Primary.Attributes["id"], err)
		}
		if input != nil {
			return fmt.Errorf("input %s still exists in Graylog", rs.Primary.Attributes["id"])
		}
	}
	return nil
}

func testAccInputResourceConfig(title string, port int) string {
	return fmt.Sprintf(`
resource "graylog_input" "test" {
  title = %q
  type  = "org.graylog2.inputs.gelf.http.GELFHttpInput"

  configuration = jsonencode({
    bind_address     = "0.0.0.0"
    port             = %d
    recv_buffer_size = 262144
  })
}
`, title, port)
}
