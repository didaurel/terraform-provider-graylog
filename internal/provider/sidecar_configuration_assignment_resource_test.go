package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// registerTestSidecar stands in for a sidecar checking in: the same
// request a real one sends (PUT /sidecars/{node_id}). Graylog can't
// delete sidecars; the CI stack is thrown away.
func registerTestSidecar(t *testing.T, nodeID, nodeName string, tags []string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"node_name":    nodeName,
		"node_details": map[string]any{"operating_system": "Linux", "tags": tags},
	})
	req, err := http.NewRequest(http.MethodPut, strings.TrimSuffix(os.Getenv("GRAYLOG_ENDPOINT"), "/")+"/sidecars/"+nodeID, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(os.Getenv("GRAYLOG_TOKEN"), "token")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Requested-By", "terraform-provider-graylog-tests")
	req.Header.Set("X-Graylog-Sidecar-Version", "1.5.0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK {
		t.Fatalf("registering test sidecar %s: HTTP %d", nodeID, resp.StatusCode)
	}
}

// TestAccSidecarConfigurationAssignment assigns two configurations to a
// registered (fake) sidecar in one apply, imports one, then lets the
// sidecar's tags select one of them and destroys both resources: the
// manual assignments go, the tag-based one stays.
func TestAccSidecarConfigurationAssignment(t *testing.T) {
	suffix := acctest.RandString(8)
	nodeID := "tf-acc-node-" + suffix
	nodeName := "tf-acc-sidecar-" + suffix
	tag := "tf-acc-tag-" + suffix

	config := testAccProviderConfig() + fmt.Sprintf(`
data "graylog_sidecar_collector" "filebeat" {
  name                  = "filebeat"
  node_operating_system = "linux"
}

data "graylog_sidecar" "by_name" {
  node_name = %[1]q
}

data "graylog_sidecar" "by_id" {
  node_id = data.graylog_sidecar.by_name.node_id
}

resource "graylog_sidecar_configuration" "manual" {
  name         = "tf-acc-assign-manual-%[2]s"
  collector_id = data.graylog_sidecar_collector.filebeat.id
  color        = "#ffffff"
  template     = "# tf-acc\n"
}

resource "graylog_sidecar_configuration" "tagged" {
  name         = "tf-acc-assign-tagged-%[2]s"
  collector_id = data.graylog_sidecar_collector.filebeat.id
  color        = "#ffffff"
  tags         = [%[3]q]
  template     = "# tf-acc\n"
}

resource "graylog_sidecar_configuration_assignment" "manual" {
  node_id          = data.graylog_sidecar.by_name.node_id
  configuration_id = graylog_sidecar_configuration.manual.id
}

resource "graylog_sidecar_configuration_assignment" "tagged" {
  node_id          = data.graylog_sidecar.by_name.node_id
  configuration_id = graylog_sidecar_configuration.tagged.id
}
`, nodeName, suffix, tag)

	assigned := func(resourceName string, wantManual bool) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			configurationID := s.RootModule().Resources[resourceName].Primary.Attributes["configuration_id"]
			sidecar, err := testAccClient().GetSidecar(context.Background(), nodeID)
			if err != nil || sidecar == nil {
				return fmt.Errorf("sidecar %s: %v", nodeID, err)
			}
			for _, a := range sidecar.Assignments {
				if a.ConfigurationID == configurationID {
					if a.Manual() != wantManual {
						return fmt.Errorf("assignment of %s: manual = %v, want %v", configurationID, a.Manual(), wantManual)
					}
					return nil
				}
			}
			return fmt.Errorf("configuration %s isn't assigned to sidecar %s: %+v", configurationID, nodeID, sidecar.Assignments)
		}
	}

	var tagged string
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			registerTestSidecar(t, nodeID, nodeName, nil)
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			sidecar, err := testAccClient().GetSidecar(context.Background(), nodeID)
			if err != nil || sidecar == nil {
				return fmt.Errorf("sidecar %s: %v", nodeID, err)
			}
			if manual := manualAssignments(sidecar); len(manual) != 0 {
				return fmt.Errorf("manual assignments left on sidecar %s: %+v", nodeID, manual)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.graylog_sidecar.by_name", "node_id", nodeID),
					resource.TestCheckResourceAttr("data.graylog_sidecar.by_name", "operating_system", "Linux"),
					resource.TestCheckResourceAttrPair("data.graylog_sidecar.by_id", "node_name", "data.graylog_sidecar.by_name", "node_name"),
					resource.TestMatchResourceAttr("graylog_sidecar_configuration_assignment.manual", "id", regexp.MustCompile("^"+nodeID+"/[0-9a-f]{24}$")),
					resource.TestCheckResourceAttrPair("graylog_sidecar_configuration_assignment.manual", "collector_id", "data.graylog_sidecar_collector.filebeat", "id"),
					resource.TestCheckResourceAttr("graylog_sidecar_configuration_assignment.manual", "assigned_from_tags.#", "0"),
					assigned("graylog_sidecar_configuration_assignment.manual", true),
					assigned("graylog_sidecar_configuration_assignment.tagged", true),
					func(s *terraform.State) error {
						tagged = s.RootModule().Resources["graylog_sidecar_configuration_assignment.tagged"].Primary.Attributes["configuration_id"]
						return nil
					},
				),
			},
			{
				ResourceName:      "graylog_sidecar_configuration_assignment.manual",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// The sidecar checks in with the tag: Graylog now assigns
				// "tagged" through it.
				PreConfig: func() { registerTestSidecar(t, nodeID, nodeName, []string{tag}) },
				Config:    config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("graylog_sidecar_configuration_assignment.tagged", "assigned_from_tags.#", "1"),
					resource.TestCheckTypeSetElemAttr("graylog_sidecar_configuration_assignment.tagged", "assigned_from_tags.*", tag),
					assigned("graylog_sidecar_configuration_assignment.tagged", false),
					assigned("graylog_sidecar_configuration_assignment.manual", true),
				),
			},
			{
				// Destroying both assignments, but not the configurations:
				// the manual one goes, the tag-based one stays.
				Config: strings.Split(config, `resource "graylog_sidecar_configuration_assignment"`)[0],
				Check: func(s *terraform.State) error {
					sidecar, err := testAccClient().GetSidecar(context.Background(), nodeID)
					if err != nil || sidecar == nil {
						return fmt.Errorf("sidecar %s: %v", nodeID, err)
					}
					var ids []string
					for _, a := range sidecar.Assignments {
						ids = append(ids, a.ConfigurationID)
					}
					if len(ids) != 1 || ids[0] != tagged {
						return fmt.Errorf("assignments left = %v, want only the tag-based %s", ids, tagged)
					}
					return nil
				},
			},
			{
				// The sidecar checks in without the tag: nothing is assigned
				// any more, so the configurations can be deleted.
				PreConfig: func() { registerTestSidecar(t, nodeID, nodeName, nil) },
				Config:    strings.Split(config, `resource "graylog_sidecar_configuration_assignment"`)[0],
				Check: func(s *terraform.State) error {
					sidecar, err := testAccClient().GetSidecar(context.Background(), nodeID)
					if err != nil || sidecar == nil || len(sidecar.Assignments) != 0 {
						return fmt.Errorf("sidecar %s = %+v (%v), want no assignment", nodeID, sidecar, err)
					}
					return nil
				},
			},
			{
				Config: testAccProviderConfig() + `
resource "graylog_sidecar_configuration_assignment" "unknown" {
  node_id          = "tf-acc-no-such-node"
  configuration_id = "000000000000000000000000"
}
`,
				ExpectError: regexp.MustCompile(`(?s)(Sidecar\s+not\s+registered|Sidecar\s+configuration\s+not\s+found)`),
			},
		},
	})
}

// TestLockSidecar: resources on the same sidecar run one at a time, on
// different sidecars in parallel.
func TestLockSidecar(t *testing.T) {
	var mu sync.Mutex
	running, maxRunning := map[string]int{}, map[string]int{}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		node := []string{"a", "b"}[i%2]
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock := lockSidecar(node)
			defer unlock()
			mu.Lock()
			running[node]++
			maxRunning[node] = max(maxRunning[node], running[node])
			mu.Unlock()
			time.Sleep(time.Millisecond)
			mu.Lock()
			running[node]--
			mu.Unlock()
		}()
	}
	wg.Wait()
	if maxRunning["a"] != 1 || maxRunning["b"] != 1 {
		t.Errorf("max concurrent per sidecar = %v, want 1 each", maxRunning)
	}
}

func TestManualAssignments(t *testing.T) {
	sidecar := &client.Sidecar{Assignments: []client.SidecarAssignment{
		{ConfigurationID: "m1", AssignedFromTags: []string{}},
		{ConfigurationID: "t1", AssignedFromTags: []string{"web"}},
		{ConfigurationID: "m2"},
	}}
	var ids []string
	for _, a := range manualAssignments(sidecar) {
		ids = append(ids, a.ConfigurationID)
	}
	if !slices.Equal(ids, []string{"m1", "m2"}) {
		t.Errorf("manual = %v, want [m1 m2]", ids)
	}
	if a := findAssignment(sidecar, "t1"); a == nil || a.Manual() {
		t.Errorf("findAssignment(t1) = %+v", a)
	}
	if a := findAssignment(sidecar, "none"); a != nil {
		t.Errorf("findAssignment(none) = %+v", a)
	}
}
