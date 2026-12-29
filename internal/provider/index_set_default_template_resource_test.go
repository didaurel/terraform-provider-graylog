package provider

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	defaultTemplateConfigRoute = "GET /system/cluster_config/org.graylog2.indexer.indexset.template.IndexSetDefaultTemplate"
	setDefaultTemplateRoute    = "PUT /system/indices/index_set_defaults"
)

// defaultTemplateState is a state for the resource with the given IDs
// ("" = null previous_template_id).
func defaultTemplateState(t *testing.T, templateID, previous string) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	var rs resource.SchemaResponse
	NewIndexSetDefaultTemplateResource().Schema(ctx, resource.SchemaRequest{}, &rs)
	state := tfsdk.State{Schema: rs.Schema}
	if diags := state.Set(ctx, indexSetDefaultTemplateResourceModel{
		ID: types.StringValue("default"), TemplateID: types.StringValue(templateID), PreviousTemplateID: stringOrNull(previous),
	}); diags.HasError() {
		t.Fatal(diags)
	}
	return state
}

func TestIndexSetDefaultTemplateCreateRecordsPrevious(t *testing.T) {
	ctx := context.Background()
	f, c := newFakeGraylog(t, map[string]fakeResponse{
		defaultTemplateConfigRoute: {http.StatusOK, `{"id":"p0"}`},
		setDefaultTemplateRoute:    {http.StatusOK, ``},
	})
	r := &indexSetDefaultTemplateResource{client: c}
	plan := defaultTemplateState(t, "t1", "")
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan(plan)}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	var got indexSetDefaultTemplateResourceModel
	resp.State.Get(ctx, &got)
	if got.TemplateID.ValueString() != "t1" || got.PreviousTemplateID.ValueString() != "p0" || got.ID.ValueString() != "default" {
		t.Errorf("state = %+v", got)
	}
	want := []string{defaultTemplateConfigRoute, setDefaultTemplateRoute + ` {"id":"t1"}`}
	if got := f.recorded(); !slices.Equal(got, want) {
		t.Errorf("requests = %q, want %q", got, want)
	}
}

func TestIndexSetDefaultTemplateDelete(t *testing.T) {
	tests := []struct {
		name         string
		templateID   string
		previous     string
		routes       map[string]fakeResponse
		wantRequests []string
		wantWarning  bool
	}{
		{
			name: "restores the previous default", templateID: "t1", previous: "p0",
			routes: map[string]fakeResponse{
				"GET /system/indices/index_sets/templates/p0": {http.StatusOK, `{"id":"p0","title":"Default"}`},
				setDefaultTemplateRoute:                       {http.StatusOK, ``},
			},
			wantRequests: []string{"GET /system/indices/index_sets/templates/p0", setDefaultTemplateRoute + ` {"id":"p0"}`},
		},
		{
			name: "previous default gone: warning, no change", templateID: "t1", previous: "p0",
			wantRequests: []string{"GET /system/indices/index_sets/templates/p0"},
			wantWarning:  true,
		},
		{
			name: "no previous default (imported): warning, no request", templateID: "t1",
			wantWarning: true,
		},
		{
			name: "previous is the current default: nothing to do", templateID: "t1", previous: "t1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, c := newFakeGraylog(t, tt.routes)
			r := &indexSetDefaultTemplateResource{client: c}
			resp := resource.DeleteResponse{}
			r.Delete(context.Background(), resource.DeleteRequest{State: defaultTemplateState(t, tt.templateID, tt.previous)}, &resp)
			if resp.Diagnostics.HasError() {
				t.Fatal(resp.Diagnostics)
			}
			if got := hasWarning(resp.Diagnostics); got != tt.wantWarning {
				t.Errorf("warning = %v, want %v (%v)", got, tt.wantWarning, resp.Diagnostics)
			}
			if got := f.recorded(); !slices.Equal(got, tt.wantRequests) {
				t.Errorf("requests = %q, want %q", got, tt.wantRequests)
			}
		})
	}
}

func hasWarning(diags diag.Diagnostics) bool {
	return diags.WarningsCount() > 0
}

// TestAccIndexSetDefaultTemplateResource makes a new template the
// default, moves the default to a second one, and checks destroy puts
// the original default back, which also lets the templates be deleted.
func TestAccIndexSetDefaultTemplateResource(t *testing.T) {
	resourceName := "graylog_index_set_default_template.test"
	prefix := acctest.RandomWithPrefix("tf-acc-default-template")
	var original string
	config := func(which string) string {
		return testAccProviderConfig() + fmt.Sprintf(`
resource "graylog_index_set_template" "a" {
  title          = "%[1]s-a"
  shards         = 1
  replicas       = 0
  index_analyzer = "standard"

  rotation_min_lifetime = "P30D"
  rotation_max_lifetime = "P40D"
  max_number_of_indices = 20
}

resource "graylog_index_set_template" "b" {
  title          = "%[1]s-b"
  shards         = 1
  replicas       = 0
  index_analyzer = "standard"

  data_tiering = {
    index_lifetime_min = "P5D"
    index_lifetime_max = "P7D"
  }
}

resource "graylog_index_set_default_template" "test" {
  template_id = graylog_index_set_template.%[2]s.id
}
`, prefix, which)
	}
	defaultIs := func(templateResource string) tfresource.TestCheckFunc {
		return func(s *terraform.State) error {
			want := s.RootModule().Resources[templateResource].Primary.ID
			got, err := testAccClient().GetDefaultIndexSetTemplateID(context.Background())
			switch {
			case err != nil:
				return err
			case got != want:
				return fmt.Errorf("default template = %q in Graylog, want %q", got, want)
			}
			return nil
		}
	}

	tfresource.Test(t, tfresource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			var err error
			if original, err = testAccClient().GetDefaultIndexSetTemplateID(context.Background()); err != nil {
				t.Fatal(err)
			}
			if original == "" {
				t.Skip("this Graylog has no default index set template to restore")
			}
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			got, err := testAccClient().GetDefaultIndexSetTemplateID(context.Background())
			switch {
			case err != nil:
				return err
			case got != original:
				return fmt.Errorf("default template = %q after destroy, want the original %q", got, original)
			}
			return testAccCheckIndexSetTemplateDestroy(s)
		},
		Steps: []tfresource.TestStep{
			{
				Config: config("a"),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr(resourceName, "id", "default"),
					tfresource.TestCheckResourceAttrPair(resourceName, "template_id", "graylog_index_set_template.a", "id"),
					func(s *terraform.State) error {
						return tfresource.TestCheckResourceAttr(resourceName, "previous_template_id", original)(s)
					},
					defaultIs("graylog_index_set_template.a"),
				),
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateId:           "default",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"previous_template_id"},
			},
			{
				Config: config("b"),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttrPair(resourceName, "template_id", "graylog_index_set_template.b", "id"),
					func(s *terraform.State) error {
						return tfresource.TestCheckResourceAttr(resourceName, "previous_template_id", original)(s)
					},
					defaultIs("graylog_index_set_template.b"),
				),
			},
		},
	})
}
