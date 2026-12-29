// index_set_template_resource.go - Terraform resource for Graylog index
// set templates
//
// A template carries an index set's settings, minus title and index
// prefix, for the web interface to pre-fill index set creation. The
// rotation/retention and data tiering attributes are graylog_index_set's
// own (index_set_strategies.go). Which template is the cluster's default is
// graylog_index_set_default_template's job.
package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ resource.Resource                   = &indexSetTemplateResource{}
	_ resource.ResourceWithConfigure      = &indexSetTemplateResource{}
	_ resource.ResourceWithImportState    = &indexSetTemplateResource{}
	_ resource.ResourceWithValidateConfig = &indexSetTemplateResource{}
)

type indexSetTemplateResource struct {
	client *client.GraylogClient
}

type indexSetTemplateResourceModel struct {
	ID            types.String `tfsdk:"id"`
	Title         types.String `tfsdk:"title"`
	Description   types.String `tfsdk:"description"`
	Shards        types.Int64  `tfsdk:"shards"`
	Replicas      types.Int64  `tfsdk:"replicas"`
	IndexAnalyzer types.String `tfsdk:"index_analyzer"`
	Default       types.Bool   `tfsdk:"default"`
	indexSetStrategyModel
}

func NewIndexSetTemplateResource() resource.Resource {
	return &indexSetTemplateResource{}
}

func (r *indexSetTemplateResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_index_set_template"
}

func (r *indexSetTemplateResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Graylog index set template: settings the web interface pre-fills when creating an index set. Index sets created through the API, including by graylog_index_set, don't use templates. Graylog refuses to delete the default template: use graylog_index_set_default_template to choose it, which puts the previous default back on destroy.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "Server-assigned template ID (used for import)",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"title": schema.StringAttribute{
				Description: "Title of the template",
				Required:    true,
			},
			"description": schema.StringAttribute{
				Description: "Description of the template. Defaults to \"\".",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			},
			"shards": schema.Int64Attribute{
				Description: "Number of shards per index",
				Required:    true,
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"replicas": schema.Int64Attribute{
				Description: "Number of replicas per index",
				Required:    true,
				Validators:  []validator.Int64{int64validator.AtLeast(0)},
			},
			"index_analyzer": schema.StringAttribute{
				Description: "Analyzer used for the indices (e.g. 'standard')",
				Required:    true,
			},
			"default": schema.BoolAttribute{
				Description: "Whether this is the cluster's default template (computed by Graylog)",
				Computed:    true,
			},
		},
	}
	for name, a := range indexSetStrategyResourceAttributes() {
		resp.Schema.Attributes[name] = a
	}
}

func (r *indexSetTemplateResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config indexSetTemplateResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(validateIndexSetStrategies(config.indexSetStrategyModel)...)
}

func (r *indexSetTemplateResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// indexSetTemplateFromPlan builds the API request body from a plan.
func indexSetTemplateFromPlan(ctx context.Context, plan indexSetTemplateResourceModel) (*client.IndexSetTemplate, error) {
	template := client.NewIndexSetTemplate(
		plan.Title.ValueString(),
		descriptionValue(plan.Description),
		plan.Shards.ValueInt64(),
		plan.Replicas.ValueInt64(),
		plan.IndexAnalyzer.ValueString(),
	)
	if err := plan.applyTo(ctx, &template.IndexSetConfig.IndexSetStrategies); err != nil {
		return nil, err
	}
	return template, nil
}

func (r *indexSetTemplateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan indexSetTemplateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	template, err := indexSetTemplateFromPlan(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid index set template configuration", err.Error())
		return
	}
	created, err := r.client.CreateIndexSetTemplate(ctx, template)
	if err != nil {
		resp.Diagnostics.AddError("Error creating index set template",
			fmt.Sprintf("Could not create index set template %s: %s%s", plan.Title.ValueString(), err, indexSetErrorHint(err, plan.RetentionStrategy.ValueString())))
		return
	}
	mapIndexSetTemplateToState(created, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *indexSetTemplateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state indexSetTemplateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	template, err := r.client.GetIndexSetTemplate(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading index set template",
			fmt.Sprintf("Could not read index set template %s: %s", state.ID.ValueString(), err))
		return
	}
	if template == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	mapIndexSetTemplateToState(template, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *indexSetTemplateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state indexSetTemplateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	template, err := indexSetTemplateFromPlan(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid index set template configuration", err.Error())
		return
	}
	id := state.ID.ValueString()
	updated, err := r.client.UpdateIndexSetTemplate(ctx, id, template)
	if err != nil {
		resp.Diagnostics.AddError("Error updating index set template",
			fmt.Sprintf("Could not update index set template %s: %s%s", id, err, indexSetErrorHint(err, plan.RetentionStrategy.ValueString())))
		return
	}
	if updated == nil {
		resp.Diagnostics.AddError("Error updating index set template",
			fmt.Sprintf("Index set template %s was updated but could not be read back", id))
		return
	}
	mapIndexSetTemplateToState(updated, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *indexSetTemplateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state indexSetTemplateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteIndexSetTemplate(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting index set template",
			fmt.Sprintf("Could not delete index set template %s: %s%s", state.ID.ValueString(), err, indexSetTemplateDeleteHint(err)))
	}
}

// indexSetTemplateDeleteHint says what to do when Graylog refuses to
// delete the default template ("Template <title> <<id>> is set as default
// and cannot be deleted", IndexSetTemplateResource.checkIsDefault, 7.x).
func indexSetTemplateDeleteHint(err error) string {
	if !strings.Contains(err.Error(), "is set as default and cannot be deleted") {
		return ""
	}
	return "\n\nThis template is the cluster's default index set template. Make another template the default (with graylog_index_set_default_template, or in the web interface under System > Indices > Index Set Templates), then destroy this one again."
}

func (r *indexSetTemplateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func mapIndexSetTemplateToState(template *client.IndexSetTemplate, model *indexSetTemplateResourceModel) {
	model.ID = types.StringValue(template.ID)
	model.Title = types.StringValue(template.Title)
	model.Description = types.StringValue(template.Description)
	model.Shards = types.Int64Value(template.IndexSetConfig.Shards)
	model.Replicas = types.Int64Value(template.IndexSetConfig.Replicas)
	model.IndexAnalyzer = types.StringValue(template.IndexSetConfig.IndexAnalyzer)
	model.Default = types.BoolValue(template.Default)
	model.indexSetStrategyModel = indexSetStrategyFromAPI(&template.IndexSetConfig.IndexSetStrategies)
}
