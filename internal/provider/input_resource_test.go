package provider

import (
	"context"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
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

// TestAggregateInputState covers aggregateInputState's multi-node
// reconciliation logic with plain maps — the only way to exercise it
// without an actual multi-node Graylog cluster (audit n°25).
// TestStaticFieldsDiff covers Update's pure diff logic: a key unchanged
// between old and new must NOT be in toUpsert (audit n°28's finding — this
// used to upsert every key in new unconditionally).
func TestStaticFieldsDiff(t *testing.T) {
	tests := []struct {
		name         string
		old, new     map[string]string
		wantToDelete []string
		wantToUpsert map[string]string
	}{
		{
			name:         "no change",
			old:          map[string]string{"environment": "staging"},
			new:          map[string]string{"environment": "staging"},
			wantToDelete: nil,
			wantToUpsert: map[string]string{},
		},
		{
			name:         "value changed",
			old:          map[string]string{"environment": "staging"},
			new:          map[string]string{"environment": "production"},
			wantToDelete: nil,
			wantToUpsert: map[string]string{"environment": "production"},
		},
		{
			name:         "key added, one unchanged",
			old:          map[string]string{"environment": "staging"},
			new:          map[string]string{"environment": "staging", "team": "sre"},
			wantToDelete: nil,
			wantToUpsert: map[string]string{"team": "sre"},
		},
		{
			name:         "key removed",
			old:          map[string]string{"environment": "staging", "team": "sre"},
			new:          map[string]string{"environment": "staging"},
			wantToDelete: []string{"team"},
			wantToUpsert: map[string]string{},
		},
		{
			name:         "empty to empty",
			old:          map[string]string{},
			new:          map[string]string{},
			wantToDelete: nil,
			wantToUpsert: map[string]string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotToDelete, gotToUpsert := staticFieldsDiff(tt.old, tt.new)
			sort.Strings(gotToDelete)
			if !reflect.DeepEqual(gotToDelete, tt.wantToDelete) {
				t.Errorf("toDelete = %v, want %v", gotToDelete, tt.wantToDelete)
			}
			if !reflect.DeepEqual(gotToUpsert, tt.wantToUpsert) {
				t.Errorf("toUpsert = %v, want %v", gotToUpsert, tt.wantToUpsert)
			}
		})
	}
}

// TestInputPresentInStates covers the pure presence check in isolation.
func TestInputPresentInStates(t *testing.T) {
	states := map[string][]client.InputState{
		"node-1": {{ID: "input-1", State: "RUNNING"}},
		"node-2": {},
	}
	if !inputPresentInStates(states, "input-1") {
		t.Error("expected input-1 to be present")
	}
	if inputPresentInStates(states, "input-2") {
		t.Error("expected input-2 to NOT be present")
	}
	if inputPresentInStates(map[string][]client.InputState{}, "input-1") {
		t.Error("expected no input present in an empty states map")
	}
}

// TestWaitForInputPresence proves the retry actually happens: a server
// that reports the input absent for the first two calls, then present,
// must still be retried until it succeeds — this is the exact scenario
// that caused a real acceptance-test failure (see the function's doc
// comment) when a brand-new input hadn't yet propagated into Graylog's
// own run-state bookkeeping.
func TestWaitForInputPresence(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusOK)
		if n < 3 {
			_, _ = w.Write([]byte(`{"node-1":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{"node-1":[{"id":"input-1","state":"RUNNING"}]}`))
	}))
	defer server.Close()

	c := client.NewGraylogClientWithToken(server.URL, "t")
	states, err := waitForInputPresence(context.Background(), c, "input-1")
	if err != nil {
		t.Fatalf("waitForInputPresence() returned an unexpected error: %v", err)
	}
	if !inputPresentInStates(states, "input-1") {
		t.Errorf("expected input-1 to be present after retrying, got: %+v", states)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Errorf("server received %d calls, want 3 (2 absent + 1 present)", got)
	}
}

// TestWaitForInputPresenceGivesUp verifies an input that's genuinely,
// persistently absent doesn't retry forever — the caller gets back the
// last (empty) snapshot after maxPresenceCheckAttempts, same as if this
// fix didn't exist, just with a bounded grace period first.
func TestWaitForInputPresenceGivesUp(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"node-1":[]}`))
	}))
	defer server.Close()

	c := client.NewGraylogClientWithToken(server.URL, "t")
	states, err := waitForInputPresence(context.Background(), c, "input-1")
	if err != nil {
		t.Fatalf("waitForInputPresence() returned an unexpected error: %v", err)
	}
	if inputPresentInStates(states, "input-1") {
		t.Errorf("expected input-1 to still be absent, got: %+v", states)
	}
	if got := atomic.LoadInt32(&calls); got != maxPresenceCheckAttempts {
		t.Errorf("server received %d calls, want %d (maxPresenceCheckAttempts)", got, maxPresenceCheckAttempts)
	}
}

func TestAggregateInputState(t *testing.T) {
	const id = "input-1"

	tests := []struct {
		name        string
		states      map[string][]client.InputState
		wantStarted bool
		wantState   string
		// repeat re-runs the same call this many times in a row (default
		// 1 when zero) — only the deterministic-order case needs more
		// than one: with just 2 node keys, an unsorted map iteration
		// would still pick the "right" one about half the time, so a
		// single run doesn't meaningfully guard against the sort being
		// removed by accident (audit n°26).
		repeat int
	}{
		{
			name:        "absent everywhere",
			states:      map[string][]client.InputState{"n1": {}, "n2": {}},
			wantStarted: false,
			wantState:   "STOPPED",
		},
		{
			name: "running on both nodes",
			states: map[string][]client.InputState{
				"n1": {{ID: id, State: "RUNNING"}},
				"n2": {{ID: id, State: "RUNNING"}},
			},
			wantStarted: true,
			wantState:   "RUNNING",
		},
		{
			name: "failed on one node",
			states: map[string][]client.InputState{
				"n1": {{ID: id, State: "RUNNING"}},
				"n2": {{ID: id, State: "FAILED"}},
			},
			wantStarted: true,
			wantState:   "FAILED",
		},
		{
			name: "present on only one node",
			states: map[string][]client.InputState{
				"n1": {{ID: id, State: "STARTING"}},
				"n2": {},
			},
			wantStarted: true,
			wantState:   "STARTING",
		},
		{
			// A node's list contains every input, not just the one being
			// looked up — proves the `if s.ID != id { continue }` filter
			// actually works, not just that a single-input list happens
			// to match.
			name: "ignores other inputs' states on the same node",
			states: map[string][]client.InputState{
				"n1": {
					{ID: "other-input", State: "FAILED"},
					{ID: id, State: "RUNNING"},
				},
			},
			wantStarted: true,
			wantState:   "RUNNING",
		},
		{
			// Node IDs are sorted before iterating (n1 before n2), so the
			// first non-RUNNING state found is deterministically n1's,
			// regardless of Go's own (random) map iteration order.
			name: "different states on two nodes, order must be deterministic",
			states: map[string][]client.InputState{
				"n2": {{ID: id, State: "STARTING"}},
				"n1": {{ID: id, State: "FAILED"}},
			},
			wantStarted: true,
			wantState:   "FAILED",
			repeat:      50,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repeat := tt.repeat
			if repeat == 0 {
				repeat = 1
			}
			for i := 0; i < repeat; i++ {
				gotStarted, gotState := aggregateInputState(tt.states, id)
				if gotStarted != tt.wantStarted {
					t.Fatalf("iteration %d: started = %v, want %v", i, gotStarted, tt.wantStarted)
				}
				if gotState != tt.wantState {
					t.Fatalf("iteration %d: state = %q, want %q", i, gotState, tt.wantState)
				}
			}
		})
	}
}
