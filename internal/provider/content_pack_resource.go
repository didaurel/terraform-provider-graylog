// content_pack_resource.go - Terraform resource uploading a Graylog
// content pack revision
//
// A revision is identified by the id and rev inside its JSON, and Graylog
// can't change it once uploaded: changing id or rev replaces the
// resource (a new revision is uploaded, the old one deleted), and any
// other change without a new rev is refused at plan time. Installing it is
// graylog_content_pack_installation's job.
package provider

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

var (
	_ resource.Resource                   = &contentPackResource{}
	_ resource.ResourceWithConfigure      = &contentPackResource{}
	_ resource.ResourceWithModifyPlan     = &contentPackResource{}
	_ resource.ResourceWithValidateConfig = &contentPackResource{}
)

type contentPackResource struct {
	client *client.GraylogClient
}

type contentPackResourceModel struct {
	ID      types.String         `tfsdk:"id"`
	Content jsontypes.Normalized `tfsdk:"content"`
	PackID  types.String         `tfsdk:"pack_id"`
	Rev     types.Int64          `tfsdk:"rev"`
	Name    types.String         `tfsdk:"name"`
}

func NewContentPackResource() resource.Resource {
	return &contentPackResource{}
}

func (r *contentPackResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_content_pack"
}

func (r *contentPackResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Uploads a Graylog content pack revision; install it with graylog_content_pack_installation. " +
			"A revision is identified by the id and rev in its JSON, and Graylog can't change it once uploaded: " +
			"changing id or rev uploads a new revision and deletes the old one, and any other change requires a new rev. " +
			"Graylog refuses to delete a revision that is still installed. Not importable: for a pack uploaded outside Terraform, " +
			"give its id and rev to graylog_content_pack_installation directly.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "<pack_id>/<rev>.",
				Computed:    true,
			},
			"content": schema.StringAttribute{
				Description: "The content pack, as the JSON Graylog's web interface downloads (use file() or jsonencode): " +
					"\"v\" = \"1\", \"id\", \"rev\", \"name\", \"parameters\", \"entities\"...",
				Required:   true,
				CustomType: jsontypes.NormalizedType{},
			},
			"pack_id": schema.StringAttribute{
				Description: "The content pack's ID, from content.",
				Computed:    true,
			},
			"rev": schema.Int64Attribute{
				Description: "The revision, from content.",
				Computed:    true,
			},
			"name": schema.StringAttribute{
				Description: "The content pack's name, from content.",
				Computed:    true,
			},
		},
	}
}

func (r *contentPackResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// contentPackIdentity reads the id, rev and name a content pack's JSON
// declares, and checks it is a version 1 content pack.
func contentPackIdentity(content string) (pack map[string]any, id string, rev int64, name string, err error) {
	pack, err = decodeJSONObject("content", content)
	if err != nil {
		return nil, "", 0, "", err
	}
	if v := fmt.Sprint(pack["v"]); v != "1" {
		return nil, "", 0, "", fmt.Errorf("content must be a version 1 content pack (\"v\" = \"1\"), not %q", v)
	}
	id, _ = pack["id"].(string)
	if strings.TrimSpace(id) == "" {
		return nil, "", 0, "", fmt.Errorf("content must have a non-empty string \"id\"")
	}
	r, ok := pack["rev"].(float64)
	if !ok || r < 1 || r != math.Trunc(r) {
		return nil, "", 0, "", fmt.Errorf("content must have an integer \"rev\" of at least 1")
	}
	name, _ = pack["name"].(string)
	return pack, id, int64(r), name, nil
}

func (r *contentPackResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config contentPackResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || config.Content.IsUnknown() || config.Content.IsNull() {
		return
	}
	if _, _, _, _, err := contentPackIdentity(config.Content.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("content"), "Invalid content pack", err.Error())
	}
}

// ModifyPlan fills the computed attributes from content at plan time, so
// that installations see the new rev, replaces the resource when id or rev
// change, and refuses any other change: Graylog can't update a revision.
func (r *contentPackResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan contentPackResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || plan.Content.IsUnknown() {
		return
	}
	_, id, rev, name, err := contentPackIdentity(plan.Content.ValueString())
	if err != nil {
		return // reported by ValidateConfig
	}
	plan.ID = types.StringValue(fmt.Sprintf("%s/%d", id, rev))
	plan.PackID = types.StringValue(id)
	plan.Rev = types.Int64Value(rev)
	plan.Name = types.StringValue(name)

	if !req.State.Raw.IsNull() {
		var state contentPackResourceModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if id != state.PackID.ValueString() || rev != state.Rev.ValueInt64() {
			resp.RequiresReplace = path.Paths{path.Root("content")}
		} else if same, diags := plan.Content.StringSemanticEquals(ctx, state.Content); !diags.HasError() && !same {
			resp.Diagnostics.AddAttributeError(path.Root("content"), "Content pack revision can't change",
				fmt.Sprintf("content changed, but not its rev (%d): Graylog can't change a revision once uploaded. Increase \"rev\" in content to upload a new revision.", rev))
			return
		}
	}
	resp.Diagnostics.Append(resp.Plan.Set(ctx, plan)...)
}

func (r *contentPackResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan contentPackResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	pack, id, rev, _, err := contentPackIdentity(plan.Content.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid content pack", err.Error())
		return
	}
	if err := r.client.CreateContentPack(ctx, pack); err != nil {
		resp.Diagnostics.AddError("Error creating content pack", fmt.Sprintf("Could not upload content pack %s rev %d: %s", id, rev, err))
		return
	}
	stored, err := r.client.GetContentPack(ctx, id, rev)
	if err != nil || stored == nil {
		resp.Diagnostics.AddError("Error reading content pack", fmt.Sprintf("Content pack %s rev %d was uploaded but can't be read back: %v", id, rev, err))
		return
	}
	r.setComputed(&plan, id, rev, stored)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *contentPackResource) setComputed(model *contentPackResourceModel, id string, rev int64, stored map[string]any) {
	model.ID = types.StringValue(fmt.Sprintf("%s/%d", id, rev))
	model.PackID = types.StringValue(id)
	model.Rev = types.Int64Value(rev)
	model.Name = types.StringValue(stringField(stored, "name"))
}

// Read only checks the revision still exists: it can't change, and
// Graylog adds properties (created_at, server_version...) to content.
func (r *contentPackResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state contentPackResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, rev := state.PackID.ValueString(), state.Rev.ValueInt64()
	stored, err := r.client.GetContentPack(ctx, id, rev)
	if err != nil {
		resp.Diagnostics.AddError("Error reading content pack", fmt.Sprintf("Could not read content pack %s rev %d: %s", id, rev, err))
		return
	}
	if stored == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	r.setComputed(&state, id, rev, stored)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update only happens when content is rewritten without changing it
// (ModifyPlan refuses anything else): nothing to send.
func (r *contentPackResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan contentPackResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *contentPackResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state contentPackResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, rev := state.PackID.ValueString(), state.Rev.ValueInt64()
	if err := r.client.DeleteContentPackRevision(ctx, id, rev); err != nil {
		hint := ""
		if strings.Contains(err.Error(), "still installations") {
			hint = "\n\nUninstall it first. For an installation managed by Terraform, reference this resource's pack_id and rev in graylog_content_pack_installation: Terraform then uninstalls before deleting the revision."
		}
		resp.Diagnostics.AddError("Error deleting content pack", fmt.Sprintf("Could not delete content pack %s rev %d: %s%s", id, rev, err, hint))
	}
}
