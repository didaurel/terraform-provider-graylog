package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// TestDataSourceModelsMatchSchemas sets each new data source's model, as
// its Read fills it, into a state built from its schema: a model field
// without an attribute, or an attribute without a field, fails here
// instead of only against a Graylog instance.
func TestDataSourceModelsMatchSchemas(t *testing.T) {
	ctx := context.Background()

	var view viewResourceModel
	view.ID, view.Title = types.StringValue("v1"), types.StringValue("t")

	var template indexSetTemplateDataSourceModel
	mapIndexSetTemplateToState(client.NewIndexSetTemplate("t", "", 1, 0, "standard"), &template.indexSetTemplateResourceModel)
	template.BuiltIn = types.BoolValue(false)

	var configuration sidecarConfigurationModel
	mapSidecarConfigurationToState(&client.SidecarConfiguration{ID: "c1", Name: "n", Tags: []string{"a"}}, &configuration)

	for _, tc := range []struct {
		dataSource datasource.DataSource
		model      any
	}{
		{NewDashboardDataSource(), view},
		{NewSavedSearchDataSource(), view},
		{NewIndexSetTemplateDataSource(), template},
		{NewSidecarConfigurationDataSource(), configuration},
	} {
		var meta datasource.MetadataResponse
		tc.dataSource.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "graylog"}, &meta)
		t.Run(meta.TypeName, func(t *testing.T) {
			var resp datasource.SchemaResponse
			tc.dataSource.Schema(ctx, datasource.SchemaRequest{}, &resp)
			if resp.Diagnostics.HasError() {
				t.Fatal(resp.Diagnostics)
			}
			state := tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(resp.Schema.Type().TerraformType(ctx), nil)}
			if diags := state.Set(ctx, tc.model); diags.HasError() {
				t.Errorf("model doesn't match the schema: %v", diags)
			}
		})
	}
}
