package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testAccDashboardConfig is a dashboard with one query and one message
// table widget. timerange and width vary between steps.
func testAccDashboardConfig(title string, rangeSeconds, width int) string {
	return testAccViewConfig("graylog_dashboard", title, rangeSeconds, width)
}

// testAccViewConfig is testAccDashboardConfig for resourceType
// (graylog_dashboard or graylog_saved_search).
func testAccViewConfig(resourceType, title string, rangeSeconds, width int) string {
	return testAccProviderConfig() + fmt.Sprintf(`
locals {
  query_id       = "6c5a8e3e-4f8a-4b8e-9d55-0a1d4c1e7a01"
  widget_id      = "0b1f6c2d-8e4a-4c0b-b7f3-5d2a9e6c4b02"
  search_type_id = "9e2d7a4c-1b3f-4e6a-8c5d-7f0a2b4e6c03"
}

resource %[4]q "test" {
  title   = %[1]q
  summary = "Created by an acceptance test"

  search = jsonencode({
    queries = [{
      id        = local.query_id
      query     = { type = "elasticsearch", query_string = "source:tf-acc" }
      timerange = { type = "relative", range = %[2]d }
      search_types = [{
        id     = local.search_type_id
        type   = "messages"
        limit  = 150
        offset = 0
      }]
    }]
  })

  state = jsonencode({
    (local.query_id) = {
      titles = { widget = { (local.widget_id) = "Messages" } }
      widgets = [{
        id   = local.widget_id
        type = "messages"
        config = {
          fields           = ["timestamp", "source", "message"]
          show_message_row = true
          show_summary     = false
        }
      }]
      widget_mapping = { (local.widget_id) = [local.search_type_id] }
      positions = {
        (local.widget_id) = { col = 1, row = 1, height = 4, width = %[3]d }
      }
    }
  })
}
`, title, rangeSeconds, width, resourceType)
}

// TestAccDashboardResource creates a dashboard, imports it, renames it
// (same search), changes its search (a new one) and its state.
func TestAccDashboardResource(t *testing.T) {
	name := "graylog_dashboard.test"
	title := "tf-acc-dashboard-" + acctest.RandString(8)
	var searchID string
	saveSearchID := func(s *terraform.State) error {
		searchID = s.RootModule().Resources[name].Primary.Attributes["search_id"]
		return nil
	}
	searchIDChanged := func(want bool) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			got := s.RootModule().Resources[name].Primary.Attributes["search_id"]
			if (got != searchID) != want {
				return fmt.Errorf("search_id %s, was %s: want changed=%v", got, searchID, want)
			}
			searchID = got
			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDashboardDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccDashboardConfig(title, 300, 12),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(name, "id"),
					resource.TestCheckResourceAttrSet(name, "search_id"),
					resource.TestCheckResourceAttr(name, "description", ""),
					saveSearchID,
				),
			},
			{
				ResourceName:            name,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"search", "state"},
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					attrs := states[0].Attributes
					for attr, want := range map[string]string{
						"search": "source:tf-acc",
						"state":  "show_message_row",
					} {
						if !strings.Contains(attrs[attr], want) {
							return fmt.Errorf("imported %s %s doesn't contain %s", attr, attrs[attr], want)
						}
					}
					return nil
				},
			},
			{
				Config: testAccDashboardConfig(title+"-renamed", 300, 12),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "title", title+"-renamed"),
					searchIDChanged(false),
				),
			},
			{
				Config: testAccDashboardConfig(title+"-renamed", 3600, 6),
				Check: resource.ComposeAggregateTestCheckFunc(
					searchIDChanged(true),
					func(s *terraform.State) error {
						view, err := testAccClient().GetView(context.Background(), s.RootModule().Resources[name].Primary.ID)
						if err != nil {
							return err
						}
						encoded, _ := json.Marshal(view["state"])
						if !strings.Contains(string(encoded), `"width":6`) {
							return fmt.Errorf("Graylog's state wasn't updated: %s", encoded)
						}
						return nil
					},
				),
			},
		},
	})
}

func testAccCheckDashboardDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "graylog_dashboard" && rs.Type != "graylog_saved_search" {
			continue
		}
		view, err := testAccClient().GetView(context.Background(), rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("error checking dashboard %s was destroyed: %w", rs.Primary.ID, err)
		}
		if view != nil {
			return fmt.Errorf("%s %s still exists in Graylog", rs.Type, rs.Primary.ID)
		}
	}
	return nil
}

// TestAccDashboardValidation checks the plan-time consistency checks.
func TestAccDashboardValidation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + `
resource "graylog_dashboard" "test" {
  title  = "x"
  search = jsonencode({ queries = [{ id = "q1", search_types = [{ id = "st1" }] }] })
  state = jsonencode({
    q2 = {
      widgets        = [{ id = "w1" }]
      widget_mapping = { w1 = ["st2"] }
      positions      = {}
    }
  })
}
`,
				PlanOnly:    true,
				ExpectError: wrappedError(`state has an entry for query "q2"`),
			},
			{
				Config: testAccProviderConfig() + `
resource "graylog_dashboard" "test" {
  title  = "x"
  search = jsonencode([1])
  state  = jsonencode({})
}
`,
				PlanOnly:    true,
				ExpectError: wrappedError("search must be a JSON object"),
			},
		},
	})
}

func TestCheckDashboard(t *testing.T) {
	search := map[string]any{"queries": []any{
		map[string]any{"id": "q1", "search_types": []any{map[string]any{"id": "st1"}}},
	}}
	ok := map[string]any{"q1": map[string]any{
		"widgets":        []any{map[string]any{"id": "w1"}},
		"widget_mapping": map[string]any{"w1": []any{"st1"}},
		"positions":      map[string]any{"w1": map[string]any{}},
	}}
	if problems := checkViewState(search, ok); len(problems) != 0 {
		t.Errorf("consistent dashboard: %v", problems)
	}

	bad := map[string]any{
		"q1": map[string]any{
			"widgets":        []any{map[string]any{"id": "w1"}},
			"widget_mapping": map[string]any{"w1": []any{"st2"}},
		},
		"q2": "not an object",
	}
	got := strings.Join(checkViewState(search, bad), "\n")
	for _, want := range []string{
		`widget_mapping maps widget "w1" to search type st2, which no query in search has.`,
		`widget "w1" has no entry in positions.`,
		`state has an entry for query "q2", which isn't the id of a query in search.`,
		`state's entry for query "q2" must be an object.`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("problems %q don't contain %q", got, want)
		}
	}
}

func TestSameJSON(t *testing.T) {
	if !sameJSON(`{"a":1,"b":[1,2]}`, `{ "b": [1, 2], "a": 1.0 }`) {
		t.Error("equal JSON reported different")
	}
	if sameJSON(`{"a":1}`, `{"a":2}`) || sameJSON(`{`, `{`) {
		t.Error("different or invalid JSON reported equal")
	}
}

// TestAccSavedSearchResource creates a saved search, checks Graylog stored
// it as one, imports it and changes its search.
func TestAccSavedSearchResource(t *testing.T) {
	name := "graylog_saved_search.test"
	title := "tf-acc-saved-search-" + acctest.RandString(8)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDashboardDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccViewConfig("graylog_saved_search", title, 300, 12),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(name, "search_id"),
					func(s *terraform.State) error {
						view, err := testAccClient().GetView(context.Background(), s.RootModule().Resources[name].Primary.ID)
						if err != nil {
							return err
						}
						if view["type"] != "SEARCH" {
							return fmt.Errorf("view type = %v, want SEARCH", view["type"])
						}
						return nil
					},
				),
			},
			{
				ResourceName:            name,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"search", "state"},
			},
			{
				Config: testAccViewConfig("graylog_saved_search", title, 3600, 12),
				Check:  resource.TestCheckResourceAttr(name, "title", title),
			},
		},
	})
}

func TestOnlyLeavesOut(t *testing.T) {
	prior := `{"parameters":[],"queries":[{"id":"q1","filter":null,"query":{"type":"elasticsearch","query_string":"x"},"search_types":[{"id":"st1","limit":150}]}]}`
	for _, tt := range []struct {
		planned string
		want    bool
	}{
		// Graylog's defaults left out, at any depth.
		{`{"queries":[{"id":"q1","query":{"query_string":"x"},"search_types":[{"id":"st1"}]}]}`, true},
		// A changed value.
		{`{"queries":[{"id":"q1","query":{"query_string":"y"},"search_types":[{"id":"st1"}]}]}`, false},
		// An added property.
		{`{"queries":[{"id":"q1","search_types":[{"id":"st1","offset":0}]}]}`, false},
		// A query fewer.
		{`{"queries":[]}`, false},
	} {
		if got := onlyLeavesOut(tt.planned, prior); got != tt.want {
			t.Errorf("onlyLeavesOut(%s) = %v, want %v", tt.planned, got, tt.want)
		}
	}
}
