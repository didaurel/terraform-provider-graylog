package provider

import (
	"context"
	"fmt"
	"math/rand"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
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
			// Create + Read — Graylog starts every input automatically.
			{
				Config: testAccProviderConfig() + testAccInputResourceConfig(title, port, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckResourceAttr(resourceName, "type", "org.graylog2.inputs.gelf.http.GELFHttpInput"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttr(resourceName, "started", "true"),
					resource.TestCheckResourceAttrSet(resourceName, "state"),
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
				Config: testAccProviderConfig() + testAccInputResourceConfig(title, port+1, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
			// Stop it (started=false) — proves Update calls StopInputCluster.
			{
				Config: testAccProviderConfig() + testAccInputResourceConfig(title, port+1, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "started", "false"),
					resource.TestCheckResourceAttr(resourceName, "state", "STOPPED"),
				),
			},
			// Start it again (started=true) — proves toggling back works.
			{
				Config: testAccProviderConfig() + testAccInputResourceConfig(title, port+1, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "started", "true"),
				),
			},
		},
	})
}

// TestAccInputResourceStaticFields proves static_fields round-trips
// through the per-key add/delete API (there's no bulk-replace endpoint —
// see the schema's doc comment): create with two fields, then a second
// step removes one and changes the other's value, proving both the
// "remove a key no longer in the map" and the "upsert a changed value"
// paths in Update.
func TestAccInputResourceStaticFields(t *testing.T) {
	resourceName := "graylog_input.static_fields_test"
	title := acctest.RandomWithPrefix("tf-acc-input-staticfields")
	port := 20000 + rand.Intn(10000)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckInputDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccInputResourceStaticFieldsConfig(title, port, map[string]string{
					"environment": "staging",
					"team":        "sre",
				}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "static_fields.%", "2"),
					resource.TestCheckResourceAttr(resourceName, "static_fields.environment", "staging"),
					resource.TestCheckResourceAttr(resourceName, "static_fields.team", "sre"),
				),
			},
			// Remove "team", change "environment"'s value.
			{
				Config: testAccProviderConfig() + testAccInputResourceStaticFieldsConfig(title, port, map[string]string{
					"environment": "production",
				}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "static_fields.%", "1"),
					resource.TestCheckResourceAttr(resourceName, "static_fields.environment", "production"),
				),
			},
			// Back to an empty map (the default).
			{
				Config: testAccProviderConfig() + testAccInputResourceStaticFieldsConfig(title, port, map[string]string{}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "static_fields.%", "0"),
				),
			},
		},
	})
}

func testAccInputResourceStaticFieldsConfig(title string, port int, staticFields map[string]string) string {
	var fields strings.Builder
	for k, v := range staticFields {
		fmt.Fprintf(&fields, "    %s = %q\n", k, v)
	}

	return fmt.Sprintf(`
resource "graylog_input" "static_fields_test" {
  title = %q
  type  = "org.graylog2.inputs.gelf.http.GELFHttpInput"

  configuration = jsonencode({
    bind_address = "0.0.0.0"
    port         = %d
  })

  static_fields = {
%s  }
}
`, title, port, fields.String())
}

// TestAccInputResourceWithSecretField proves the secret_configuration
// split works end-to-end: without it, a GELF TCP input with
// tls_key_password set would show a non-empty plan on every single
// refresh, since Graylog never returns the plaintext (and its encrypted
// representation isn't even consistent across endpoints — confirmed
// empirically). ExpectEmptyPlan is the actual proof — a
// resource.TestCheckResourceAttr on "configuration" can't usefully assert
// "no diff" the way a plan check can. Also proves configuration itself
// never contains the secret key, and that bumping
// secret_configuration_version to rotate the secret applies cleanly.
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
				Config: testAccProviderConfig() + testAccInputResourceWithSecretConfig(title, port, "tf-acc-test-secret-password", "1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					resource.TestCheckNoResourceAttr(resourceName, "secret_configuration"),
					testAccCheckConfigurationExcludesKey(resourceName, "tls_key_password"),
					resource.TestCheckResourceAttr(resourceName, "secret_keys_set.#", "1"),
					resource.TestCheckTypeSetElemAttr(resourceName, "secret_keys_set.*", "tls_key_password"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			// Rotating the secret (new value + bumped version) should
			// apply cleanly and still leave an empty plan afterward.
			{
				Config: testAccProviderConfig() + testAccInputResourceWithSecretConfig(title, port, "tf-acc-test-secret-password-2", "2"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "secret_configuration"),
					testAccCheckConfigurationExcludesKey(resourceName, "tls_key_password"),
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

// TestAccInputResourceGELFHTTPTLSPadding is a regression test for a real
// user-reported bug (2026-12-21): a GELFHttpInput with TLS enabled, set
// up with only 6 configuration keys, got back a "Provider produced
// inconsistent result after apply" on a plain Update (toggling started),
// because Graylog's GELFHttpInput config padded the response with extra
// server-side-default keys (decompress_size_limit, enable_bulk_receiving,
// enable_cors, idle_writer_timeout, max_chunk_size, max_message_size,
// number_worker_threads, override_source, tls_client_auth_cert_file) that
// mapInputToState used to store verbatim instead of filtering to the
// user's own configuration (see filterToReference in config_filter.go,
// the same fix already applied to event_definition/event_notification/
// lookup_cache/lookup_data_adapter). GELF TCP's existing secret-field
// test also enables TLS but never caught this: GELFTCPInput's config
// doesn't have these HTTP-transport-specific tuning keys at all.
func TestAccInputResourceGELFHTTPTLSPadding(t *testing.T) {
	resourceName := "graylog_input.tls_padding_test"
	title := acctest.RandomWithPrefix("tf-acc-input-tls-padding")
	port := 20000 + rand.Intn(10000)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckInputDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + testAccInputResourceGELFHTTPTLSConfig(title, port, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "title", title),
					testAccCheckConfigurationExcludesKey(resourceName, "enable_cors"),
					testAccCheckConfigurationExcludesKey(resourceName, "number_worker_threads"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			// A real Update (toggling started, not just a refresh) is
			// exactly the path the original bug report hit — Create
			// alone never exercised it.
			{
				Config: testAccProviderConfig() + testAccInputResourceGELFHTTPTLSConfig(title, port, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckConfigurationExcludesKey(resourceName, "enable_cors"),
					testAccCheckConfigurationExcludesKey(resourceName, "number_worker_threads"),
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

func testAccInputResourceGELFHTTPTLSConfig(title string, port int, started bool) string {
	return fmt.Sprintf(`
resource "graylog_input" "tls_padding_test" {
  title   = %q
  type    = "org.graylog2.inputs.gelf.http.GELFHttpInput"
  started = %t

  configuration = jsonencode({
    bind_address    = "0.0.0.0"
    port            = %d
    tls_enable      = true
    tls_client_auth = "disabled"
    tls_cert_file   = "/etc/graylog/cert.pem"
    tls_key_file    = "/etc/graylog/key.pem"
  })
}
`, title, started, port)
}

// TestAccInputResourceSecretKeyInConfiguration proves ModifyPlan catches a
// secret/encrypted key placed in "configuration" instead of
// "secret_configuration" at plan time, rather than letting it apply and
// fail later as a confusing "Provider produced inconsistent result after
// apply" once Read drops the key from configuration.
func TestAccInputResourceSecretKeyInConfiguration(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-input-misplaced-secret")
	port := 20000 + rand.Intn(10000)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckInputDestroy,
		Steps: []resource.TestStep{
			// PlanOnly proves the error arrives at plan time, before the
			// input is ever created — the entire point of ModifyPlan over
			// letting this fail inside Create/Update.
			{
				Config:      testAccProviderConfig() + testAccInputResourceSecretKeyInConfigurationConfig(title, port),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`"tls_key_password" is an encrypted field`),
			},
		},
	})
}

func testAccInputResourceSecretKeyInConfigurationConfig(title string, port int) string {
	return fmt.Sprintf(`
resource "graylog_input" "misplaced_secret" {
  title = %q
  type  = "org.graylog2.inputs.gelf.tcp.GELFTCPInput"

  configuration = jsonencode({
    bind_address      = "0.0.0.0"
    port              = %d
    tls_enable        = true
    tls_cert_file     = "/etc/graylog/cert.pem"
    tls_key_file      = "/etc/graylog/key.pem"
    tls_key_password  = "should-be-in-secret-configuration-instead"
  })
}
`, title, port)
}

// TestAccInputResourceDuplicateSecretKey proves a key present in both
// "configuration" and "secret_configuration" only produces a warning, not
// an error — the plan must still succeed. There's no public API in
// terraform-plugin-testing to assert on a specific warning's text (and
// ConfigPlanChecks can't be combined with PlanOnly — it has no apply
// phase to check at), so PlanOnly with no ExpectError is the available
// proof: if this warning were ever accidentally turned into an error,
// this test would start failing. ExpectNonEmptyPlan is unrelated to that
// proof — it's just acknowledging this is a fresh resource's create
// plan, not an idempotency check.
func TestAccInputResourceDuplicateSecretKey(t *testing.T) {
	title := acctest.RandomWithPrefix("tf-acc-input-dup-secret")
	port := 20000 + rand.Intn(10000)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckInputDestroy,
		Steps: []resource.TestStep{
			{
				Config:   testAccProviderConfig() + testAccInputResourceDuplicateSecretKeyConfig(title, port),
				PlanOnly: true,
				// This is a fresh resource, not a no-op refresh: the plan
				// is naturally non-empty (one create action). What's
				// actually being proven here is that a duplicate key only
				// warns rather than erroring — ExpectNonEmptyPlan just
				// acknowledges the plan has a change so PlanOnly doesn't
				// also fail on that.
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func testAccInputResourceDuplicateSecretKeyConfig(title string, port int) string {
	return fmt.Sprintf(`
resource "graylog_input" "dup_secret" {
  title = %q
  type  = "org.graylog2.inputs.gelf.tcp.GELFTCPInput"

  configuration = jsonencode({
    bind_address  = "0.0.0.0"
    port          = %d
    tls_enable    = true
    tls_cert_file = "/etc/graylog/cert.pem"
    tls_key_file  = "/etc/graylog/key.pem"
  })

  // "port" is not an encrypted field, so this only exercises the
  // duplicate-key warning, not the misplaced-encrypted-key error.
  secret_configuration = jsonencode({
    tls_key_password = "tf-acc-test-secret-password"
    port              = %d
  })
  secret_configuration_version = "1"
}
`, title, port, port)
}

// testAccCheckConfigurationExcludesKey verifies the "configuration"
// attribute's JSON does not contain key — proving secret fields are
// excluded from it entirely, not merely tolerated.
func testAccCheckConfigurationExcludesKey(resourceName, key string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource not found: %s", resourceName)
		}
		configuration := rs.Primary.Attributes["configuration"]
		if strings.Contains(configuration, key) {
			return fmt.Errorf("configuration unexpectedly contains %q: %s", key, configuration)
		}
		return nil
	}
}

func testAccInputResourceWithSecretConfig(title string, port int, secretPassword, secretVersion string) string {
	return fmt.Sprintf(`
resource "graylog_input" "secret_test" {
  title = %q
  type  = "org.graylog2.inputs.gelf.tcp.GELFTCPInput"

  configuration = jsonencode({
    bind_address  = "0.0.0.0"
    port          = %d
    tls_enable    = true
    tls_cert_file = "/etc/graylog/cert.pem"
    tls_key_file  = "/etc/graylog/key.pem"
  })

  secret_configuration = jsonencode({
    tls_key_password = %q
  })
  secret_configuration_version = %q
}
`, title, port, secretPassword, secretVersion)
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

func testAccInputResourceConfig(title string, port int, started bool) string {
	return fmt.Sprintf(`
resource "graylog_input" "test" {
  title   = %q
  type    = "org.graylog2.inputs.gelf.http.GELFHttpInput"
  started = %t

  configuration = jsonencode({
    bind_address     = "0.0.0.0"
    port             = %d
    recv_buffer_size = 262144
  })
}
`, title, started, port)
}

// TestInputSettingsChanged: the PUT (which restarts a running input) is
// skipped when only static_fields or started change, and a configuration
// written differently but equal as JSON doesn't count as a change.
func TestInputSettingsChanged(t *testing.T) {
	base := inputResourceModel{
		Title:                      types.StringValue("t"),
		Type:                       types.StringValue("org.graylog2.inputs.gelf.http.GELFHttpInput"),
		Configuration:              jsontypes.NewNormalizedValue(`{"port":12201,"bind_address":"0.0.0.0"}`),
		SecretConfigurationVersion: types.StringNull(),
		Started:                    types.BoolValue(true),
	}
	for _, tc := range []struct {
		name   string
		change func(*inputResourceModel)
		want   bool
	}{
		{"nothing", func(*inputResourceModel) {}, false},
		{"started and static fields only", func(m *inputResourceModel) {
			m.Started = types.BoolValue(false)
			m.StaticFields = types.MapNull(types.StringType)
		}, false},
		{"same configuration, other formatting", func(m *inputResourceModel) {
			m.Configuration = jsontypes.NewNormalizedValue("{\n  \"bind_address\": \"0.0.0.0\",\n  \"port\": 12201\n}")
		}, false},
		{"title", func(m *inputResourceModel) { m.Title = types.StringValue("t2") }, true},
		{"type", func(m *inputResourceModel) { m.Type = types.StringValue("other") }, true},
		{"configuration", func(m *inputResourceModel) {
			m.Configuration = jsontypes.NewNormalizedValue(`{"port":12202,"bind_address":"0.0.0.0"}`)
		}, true},
		{"secret version", func(m *inputResourceModel) { m.SecretConfigurationVersion = types.StringValue("2") }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := base
			tc.change(&plan)
			got, diags := inputSettingsChanged(context.Background(), plan, base)
			if diags.HasError() {
				t.Fatal(diags)
			}
			if got != tc.want {
				t.Errorf("inputSettingsChanged = %v, want %v", got, tc.want)
			}
		})
	}
}
