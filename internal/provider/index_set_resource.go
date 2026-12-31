// index_set_resource.go - Terraform resource for Graylog index sets
//
// Implements the full CRUD lifecycle. Unlike graylog_role/graylog_user
// (keyed by name/username), Graylog addresses index sets by an opaque
// server-assigned ID — title and index_prefix are not usable as API path
// identifiers, so "id" is a real Computed attribute here, and import uses
// that ID rather than a human-chosen name.
package provider

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// Compile-time interface checks
var (
	_ resource.Resource                   = &indexSetResource{}
	_ resource.ResourceWithConfigure      = &indexSetResource{}
	_ resource.ResourceWithImportState    = &indexSetResource{}
	_ resource.ResourceWithUpgradeState   = &indexSetResource{}
	_ resource.ResourceWithValidateConfig = &indexSetResource{}
)

// indexSetResource implements the graylog_index_set resource
type indexSetResource struct {
	client *client.GraylogClient
}

// indexSetResourceModel maps the Terraform schema to Go types.
type indexSetResourceModel struct {
	ID                     types.String   `tfsdk:"id"`
	Title                  types.String   `tfsdk:"title"`
	Description            types.String   `tfsdk:"description"`
	IndexPrefix            types.String   `tfsdk:"index_prefix"`
	Shards                 types.Int64    `tfsdk:"shards"`
	Replicas               types.Int64    `tfsdk:"replicas"`
	IndexAnalyzer          types.String   `tfsdk:"index_analyzer"`
	DeleteIndicesOnDestroy types.Bool     `tfsdk:"delete_indices_on_destroy"`
	Default                types.Bool     `tfsdk:"default"`
	Writable               types.Bool     `tfsdk:"writable"`
	CanBeDefault           types.Bool     `tfsdk:"can_be_default"`
	CreatedAt              types.String   `tfsdk:"created_at"`
	Timeouts               timeouts.Value `tfsdk:"timeouts"`
	indexSetStrategyModel
}

// indexSetCreateTimeout is timeouts.create's default.
const indexSetCreateTimeout = time.Minute

// NewIndexSetResource is the constructor called by the provider
func NewIndexSetResource() resource.Resource {
	return &indexSetResource{}
}

// Metadata sets the resource type name: "graylog_index_set"
func (r *indexSetResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_index_set"
}

// Schema defines the attributes available in the .tf file. The rotation
// and retention attributes come from index_set_strategies.go.
func (r *indexSetResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// Version 1 (0.2.0): attribute renames, see UpgradeState.
		Version:     1,
		Description: "Manages a Graylog index set",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Server-assigned index set ID (used for import)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"title": schema.StringAttribute{
				Description: "Title of the index set",
				Required:    true,
			},
			// Computed: Graylog always returns a description (an empty
			// string if none was set) — see graylog_role's description for
			// why this needs Computed too.
			"description": schema.StringAttribute{
				Description: "Description of the index set. Defaults to \"\".",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			},
			"index_prefix": schema.StringAttribute{
				Description: "Prefix for the underlying Elasticsearch/OpenSearch indices (cannot be changed after creation)",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"shards": schema.Int64Attribute{
				Description: "Number of shards per index",
				Required:    true,
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
				},
			},
			"replicas": schema.Int64Attribute{
				Description: "Number of replicas per index",
				Required:    true,
				Validators: []validator.Int64{
					int64validator.AtLeast(0),
				},
			},
			"index_analyzer": schema.StringAttribute{
				Description: "Analyzer used for the indices (e.g. 'standard')",
				Required:    true,
			},
			// Defaults to false (an unset Optional bool reads back as
			// false): deleting an index set also happens on a
			// RequiresReplace (e.g. changing index_prefix), and silently
			// wiping log data on every such replace is a bad default.
			"delete_indices_on_destroy": schema.BoolAttribute{
				Description: "Whether destroying this resource also deletes the underlying Elasticsearch/OpenSearch indices, not just the index set configuration. Defaults to false.",
				Optional:    true,
			},
			"default": schema.BoolAttribute{
				Description: "Whether this is the cluster's default index set (computed by Graylog)",
				Computed:    true,
			},
			"writable": schema.BoolAttribute{
				Description: "Whether the index set accepts writes (always true for index sets created by this provider)",
				Computed:    true,
			},
			// UseStateForUnknown: this never changes after creation, so
			// there's no reason for every subsequent plan to show it as
			// "(known after apply)" — unlike e.g. "writable"/"default",
			// which genuinely can change out from under Terraform.
			"can_be_default": schema.BoolAttribute{
				Description: "Whether this index set is eligible to become the default (computed by Graylog)",
				Computed:    true,
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"created_at": schema.StringAttribute{
				Description: "Timestamp the index set was created at (computed by Graylog)",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
	resp.Schema.Blocks = map[string]schema.Block{
		"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true}),
	}
	resp.Schema.Description += ". timeouts.create (default 1m) bounds how long creating it waits for Graylog to be able to read the new index set, which can take a moment on a loaded instance."
	for name, a := range indexSetStrategyResourceAttributes() {
		resp.Schema.Attributes[name] = a
	}
}

// ValidateConfig checks the rotation attributes match rotation_strategy.
func (r *indexSetResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config indexSetResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(validateIndexSetStrategies(config.indexSetStrategyModel)...)
}

// Configure receives the API client from the provider
func (r *indexSetResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// Create builds an IndexSet from the plan and calls the API to create it
func (r *indexSetResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan indexSetResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	indexSet, err := indexSetFromPlan(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid index set configuration", err.Error())
		return
	}

	createTimeout, diags := plan.Timeouts.Create(ctx, indexSetCreateTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	deadline := time.Now().Add(createTimeout)

	created, err := r.client.CreateIndexSet(ctx, indexSet)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating index set",
			fmt.Sprintf("Could not create index set %s: %s%s", plan.Title.ValueString(), err, indexSetErrorHint(err, plan.RetentionStrategy.ValueString())),
		)
		return
	}

	readable, err := waitForIndexSet(ctx, r.client, created.ID, deadline)
	if err != nil {
		// Store the ID anyway: the index set exists, and losing track of
		// it would leave an orphan Terraform no longer knows about.
		r.mapIndexSetToState(created, &plan)
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
		resp.Diagnostics.AddError(
			"Error reading created index set",
			fmt.Sprintf("Index set %s was created but could not be read back: %s", created.ID, err),
		)
		return
	}
	if readable != nil {
		created = readable
	} else {
		resp.Diagnostics.AddWarning("Index set not readable yet",
			fmt.Sprintf("Index set %s was created, but Graylog still couldn't read it within timeouts.create (%s). Until it can, a plan may show it as missing and want to create it again: wait before applying again, and set a longer timeouts.create on a slow instance.", created.ID, createTimeout))
	}

	r.mapIndexSetToState(created, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// indexSetFromPlan builds the API request body from a plan.
func indexSetFromPlan(ctx context.Context, plan indexSetResourceModel) (*client.IndexSet, error) {
	indexSet := client.NewIndexSet(
		plan.Title.ValueString(),
		descriptionValue(plan.Description),
		plan.IndexPrefix.ValueString(),
		plan.Shards.ValueInt64(),
		plan.Replicas.ValueInt64(),
		plan.IndexAnalyzer.ValueString(),
	)
	if err := plan.applyTo(ctx, &indexSet.IndexSetStrategies); err != nil {
		return nil, err
	}
	return indexSet, nil
}

// Read fetches the current index set from Graylog and updates the Terraform state
func (r *indexSetResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state indexSetResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	indexSet, err := r.client.GetIndexSet(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading index set",
			fmt.Sprintf("Could not read index set %s: %s", state.ID.ValueString(), err),
		)
		return
	}

	if indexSet == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	r.mapIndexSetToState(indexSet, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update sends the new attribute values to the API
func (r *indexSetResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan indexSetResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state indexSetResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	indexSet, err := indexSetFromPlan(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid index set configuration", err.Error())
		return
	}
	// Graylog's update endpoint requires "id" in the request body too, not
	// just the URL path (confirmed via a real 400 "Missing required
	// properties: id" error).
	indexSet.ID = state.ID.ValueString()

	updated, err := r.client.UpdateIndexSet(ctx, state.ID.ValueString(), indexSet)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating index set",
			fmt.Sprintf("Could not update index set %s: %s%s", state.ID.ValueString(), err, indexSetErrorHint(err, plan.RetentionStrategy.ValueString())),
		)
		return
	}

	r.mapIndexSetToState(updated, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete removes the index set (and its underlying indices) from Graylog
func (r *indexSetResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state indexSetResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteIndexSet(ctx, state.ID.ValueString(), state.DeleteIndicesOnDestroy.ValueBool()); err != nil {
		resp.Diagnostics.AddError(
			"Error deleting index set",
			fmt.Sprintf("Could not delete index set %s: %s", state.ID.ValueString(), err),
		)
	}
}

// ImportState allows `terraform import graylog_index_set.example <id>`
func (r *indexSetResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// mapIndexSetToState maps API response fields to the Terraform state model.
func (r *indexSetResource) mapIndexSetToState(indexSet *client.IndexSet, model *indexSetResourceModel) {
	model.ID = types.StringValue(indexSet.ID)
	model.Title = types.StringValue(indexSet.Title)
	model.Description = types.StringValue(indexSet.Description)
	model.IndexPrefix = types.StringValue(indexSet.IndexPrefix)
	model.Shards = types.Int64Value(indexSet.Shards)
	model.Replicas = types.Int64Value(indexSet.Replicas)
	model.IndexAnalyzer = types.StringValue(indexSet.IndexAnalyzer)
	model.indexSetStrategyModel = indexSetStrategyFromAPI(&indexSet.IndexSetStrategies)
	model.Default = types.BoolValue(indexSet.Default)
	model.Writable = types.BoolValue(indexSet.Writable)
	model.CanBeDefault = types.BoolValue(indexSet.CanBeDefault)
	model.CreatedAt = types.StringValue(normalizeTimestamp(indexSet.CreationDate))
}

// indexSetGetter is the part of the client waitForIndexSet needs, so unit
// tests can fake it.
type indexSetGetter interface {
	GetIndexSet(ctx context.Context, id string) (*client.IndexSet, error)
}

// indexSetReadDelay is the delay between two reads in waitForIndexSet, a
// variable so unit tests can shrink it.
var indexSetReadDelay = 200 * time.Millisecond

// waitForIndexSet polls GET /system/indices/index_sets/{id} until the new
// index set is found. Graylog answers that GET from its IndexSetRegistry
// and 404s when the ID isn't there yet (IndexSetsResource.get, 7.x); the
// registry catches up with a creation asynchronously. Without this wait
// the refresh right after an apply could read the brand-new index set as
// deleted and plan to create it again (seen in CI, 2026-12-28). Waiting
// here also means resources that reference the index set (streams) are
// only created once Graylog can resolve it.
//
// Returns the index set as GET returns it, or nil if it is still not
// readable at deadline (timeouts.create, counted from the start of
// Create): the caller then keeps the create response and warns.
func waitForIndexSet(ctx context.Context, c indexSetGetter, id string, deadline time.Time) (*client.IndexSet, error) {
	for {
		indexSet, err := c.GetIndexSet(ctx, id)
		if err != nil || indexSet != nil || !time.Now().Before(deadline) {
			return indexSet, err
		}
		select {
		case <-ctx.Done():
			return nil, nil
		case <-time.After(min(indexSetReadDelay, time.Until(deadline))):
		}
	}
}

// UpgradeState migrates a 0.1.x (version 0) state: see state_upgrade.go.
func (r *indexSetResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: rawStateUpgrader(r, renameAttributes(map[string]string{"creation_date": "created_at"})),
	}
}
