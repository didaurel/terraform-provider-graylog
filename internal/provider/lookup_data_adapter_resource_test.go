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
)

// TestSecretConfigKeysSet covers the pure decode/convert logic Create and
// Update both rely on to populate secret_keys_set, without needing a real
// Graylog instance.
func TestSecretConfigKeysSet(t *testing.T) {
	tests := []struct {
		name      string
		secret    jsontypes.Normalized
		wantCount int
	}{
		{
			name:      "null secret_configuration",
			secret:    jsontypes.NewNormalizedNull(),
			wantCount: 0,
		},
		{
			name:      "empty object",
			secret:    jsontypes.NewNormalizedValue("{}"),
			wantCount: 0,
		},
		{
			name:      "two keys",
			secret:    jsontypes.NewNormalizedValue(`{"api_key":"x","password":"y"}`),
			wantCount: 2,
		},
		{
			// decodeDataAdapterConfig's own error path — Create/Update
			// already validate secret_configuration independently, so this just
			// has to fail safe (empty set) rather than panic.
			name:      "invalid JSON",
			secret:    jsontypes.NewNormalizedValue("not json"),
			wantCount: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set, diags := secretConfigKeysSet(context.Background(), tt.secret)
			if diags.HasError() {
				t.Fatalf("secretConfigKeysSet() returned diagnostics: %v", diags)
			}
			if got := len(set.Elements()); got != tt.wantCount {
				t.Errorf("secretConfigKeysSet() = %d elements, want %d", got, tt.wantCount)
			}
		})
	}
}

func TestAccLookupDataAdapterResource(t *testing.T) {
	resourceName := "graylog_lookup_data_adapter.test"
	// No hyphen, same precaution as graylog_grok_pattern's name (unverified
	// either way for lookup adapter names, cheap to avoid regardless).
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_adapter"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLookupDataAdapterDestroy,
		Steps: []resource.TestStep{
			// Create + Read
			{
				Config: testAccProviderConfig() + testAccLookupDataAdapterResourceConfig(name, "/tmp/tf-acc-lookup.csv"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttr(resourceName, "custom_error_ttl_enabled", "false"),
				),
			},
			// ImportState
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Update (config changes, full replace) + Read
			{
				Config: testAccProviderConfig() + testAccLookupDataAdapterResourceConfig(name, "/tmp/tf-acc-lookup-2.csv"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
		},
	})
}

// TestAccLookupDataAdapterResourceSecretConfig proves secret_configuration's keys
// are actually merged into the request Graylog receives, using "path" (an
// ordinary required csvfile key) as a stand-in secret: this provider
// doesn't care whether a key is "really" secret, it just merges whatever
// secret_configuration contains into config before sending — see
// lookup_data_adapter_resource.go's top comment. No ImportState step here:
// unlike the plain Create/Read/Update test above, importing THIS adapter
// would pull "path" into state as an ordinary config key on that one first
// Read (the documented gap), which is a separate concern from what this
// test is proving.
func TestAccLookupDataAdapterResourceSecretConfig(t *testing.T) {
	resourceName := "graylog_lookup_data_adapter.secret_test"
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_adapter_secret"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLookupDataAdapterDestroy,
		Steps: []resource.TestStep{
			// Create + Read: "path" lives only in secret_configuration, never in
			// config, and the adapter still works (proving the merge
			// actually reached Graylog — an adapter missing its required
			// "path" key would fail Create outright).
			{
				Config: testAccProviderConfig() + testAccLookupDataAdapterResourceSecretConfigConfig(name, "/tmp/tf-acc-lookup-secret.csv", "v1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttr(resourceName, "secret_keys_set.#", "1"),
					resource.TestCheckTypeSetElemAttr(resourceName, "secret_keys_set.*", "path"),
					resource.TestCheckNoResourceAttr(resourceName, "secret_configuration"),
				),
			},
			// Bumping secret_configuration_version alone re-sends secret_configuration
			// on this full-replace PUT (no "only on version change" gating
			// like graylog_input's PATCH-style secret_configuration) —
			// proves the adapter still has "path" set after an Update,
			// not silently cleared.
			{
				Config: testAccProviderConfig() + testAccLookupDataAdapterResourceSecretConfigConfig(name, "/tmp/tf-acc-lookup-secret.csv", "v2"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttr(resourceName, "secret_keys_set.#", "1"),
				),
			},
		},
	})
}

// TestAccLookupDataAdapterResourceDuplicateSecretKey proves ModifyPlan
// rejects a key set in both configuration and secret_configuration outright (an error,
// unlike graylog_event_notification's identical-looking check, which only
// warns — see ModifyPlan's doc comment for why this one can't be just a
// warning: the key would otherwise land back in state in plain text).
func TestAccLookupDataAdapterResourceDuplicateSecretKey(t *testing.T) {
	name := strings.ReplaceAll(acctest.RandomWithPrefix("tf_acc_adapter_dup"), "-", "_")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testAccProviderConfig() + testAccLookupDataAdapterResourceDuplicateSecretKeyConfig(name),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`set in both configuration and secret_configuration`),
			},
		},
	})
}

func testAccLookupDataAdapterResourceDuplicateSecretKeyConfig(name string) string {
	return fmt.Sprintf(`
resource "graylog_lookup_data_adapter" "dup_secret" {
  title       = %[1]q
  description = "Created by an acceptance test"
  name        = %[1]q

  configuration = jsonencode({
    type                    = "csvfile"
    path                    = "/tmp/tf-acc-lookup-dup.csv"
    separator               = ","
    quotechar               = "\""
    key_column              = "key"
    value_column            = "value"
    check_interval          = 60
    case_insensitive_lookup = false
    multi_value_lookup      = false
    cidr_lookup             = false
  })

  secret_configuration = jsonencode({
    path = "/tmp/tf-acc-lookup-dup-secret.csv"
  })
  secret_configuration_version = "1"
}
`, name)
}

// testAccCheckLookupDataAdapterDestroy verifies every
// graylog_lookup_data_adapter in the test's final state is actually gone
// from Graylog, not just absent from Terraform state.
func testAccCheckLookupDataAdapterDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_lookup_data_adapter" {
			continue
		}
		adapter, err := testAccClient().GetDataAdapter(context.Background(), rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("error checking data adapter %s was destroyed: %w", rs.Primary.ID, err)
		}
		if adapter != nil {
			return fmt.Errorf("data adapter %s still exists in Graylog", rs.Primary.ID)
		}
	}
	return nil
}

func testAccLookupDataAdapterResourceConfig(name, path string) string {
	return fmt.Sprintf(`
resource "graylog_lookup_data_adapter" "test" {
  title       = %[1]q
  description = "Created by an acceptance test"
  name        = %[1]q

  configuration = jsonencode({
    type                    = "csvfile"
    path                    = %[2]q
    separator               = ","
    quotechar               = "\""
    key_column              = "key"
    value_column            = "value"
    check_interval          = 60
    case_insensitive_lookup = false
    multi_value_lookup      = false
    cidr_lookup             = false
  })
}
`, name, path)
}

// testAccLookupDataAdapterResourceSecretConfigConfig is identical to
// testAccLookupDataAdapterResourceConfig except "path" is supplied via
// secret_configuration instead of config.
func testAccLookupDataAdapterResourceSecretConfigConfig(name, path, secretVersion string) string {
	return fmt.Sprintf(`
resource "graylog_lookup_data_adapter" "secret_test" {
  title       = %[1]q
  description = "Created by an acceptance test"
  name        = %[1]q

  configuration = jsonencode({
    type                    = "csvfile"
    separator               = ","
    quotechar               = "\""
    key_column              = "key"
    value_column            = "value"
    check_interval          = 60
    case_insensitive_lookup = false
    multi_value_lookup      = false
    cidr_lookup             = false
  })

  secret_configuration = jsonencode({
    path = %[2]q
  })
  secret_configuration_version = %[3]q
}
`, name, path, secretVersion)
}
