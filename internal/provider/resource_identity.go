// resource_identity.go - resource identity for resources with a composite ID
//
// graylog_extractor, graylog_stream_rule and graylog_stream_output are
// nested under another object, so their import ID is "<parent>/<child>".
// Resource identity (Terraform and OpenTofu 1.12+) lets an import block
// name both parts instead:
//
//	import {
//	  to       = graylog_stream_rule.example
//	  identity = { stream_id = "...", rule_id = "..." }
//	}
//
// The "<parent>/<child>" string keeps working, on every version. Older
// versions ignore the identity the provider reports.
package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// compositeIdentity describes a two-part identity: the parent object's ID
// (e.g. a stream) and the nested object's ID (e.g. one of its rules).
type compositeIdentity struct {
	parentAttr, parentDesc string
	childAttr, childDesc   string
}

func (c compositeIdentity) schema() identityschema.Schema {
	return identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			c.parentAttr: identityschema.StringAttribute{Description: c.parentDesc, RequiredForImport: true},
			c.childAttr:  identityschema.StringAttribute{Description: c.childDesc, RequiredForImport: true},
		},
	}
}

// set records parent and child as the resource's identity. identity is
// never nil for a resource with an identity schema; the check only guards
// against a framework change.
func (c compositeIdentity) set(ctx context.Context, identity *tfsdk.ResourceIdentity, parent, child string) diag.Diagnostics {
	if identity == nil {
		return nil
	}
	var diags diag.Diagnostics
	diags.Append(identity.SetAttribute(ctx, path.Root(c.parentAttr), parent)...)
	diags.Append(identity.SetAttribute(ctx, path.Root(c.childAttr), child)...)
	return diags
}

// remove drops a resource that no longer exists from state, in Read. The
// framework requires a non-null identity after every Read, even one that
// removes the resource, and the identity is null when none was stored yet:
// with Terraform/OpenTofu below 1.12, or for state written before this
// provider version. So set it first, from the IDs still in state.
func (c compositeIdentity) remove(ctx context.Context, resp *resource.ReadResponse, parent, child string) {
	resp.Diagnostics.Append(c.set(ctx, resp.Identity, parent, child)...)
	resp.State.RemoveResource(ctx)
}

// importIDs returns the parent and child IDs of an import, given either as
// the "<parent>/<child>" import ID or as an identity.
func (c compositeIdentity) importIDs(ctx context.Context, req resource.ImportStateRequest) (string, string, diag.Diagnostics) {
	var diags diag.Diagnostics

	if req.ID != "" {
		parent, child, ok := strings.Cut(req.ID, "/")
		if !ok || parent == "" || child == "" {
			diags.AddError("Unexpected Import Identifier",
				fmt.Sprintf("Expected import identifier with format: %s/%s. Got: %q", c.parentAttr, c.childAttr, req.ID))
		}
		return parent, child, diags
	}

	if req.Identity == nil {
		diags.AddError("Missing Import Identifier",
			fmt.Sprintf("Import needs either an ID (%s/%s) or an identity.", c.parentAttr, c.childAttr))
		return "", "", diags
	}
	var parent, child types.String
	diags.Append(req.Identity.GetAttribute(ctx, path.Root(c.parentAttr), &parent)...)
	diags.Append(req.Identity.GetAttribute(ctx, path.Root(c.childAttr), &child)...)
	if diags.HasError() {
		return "", "", diags
	}
	if parent.ValueString() == "" || child.ValueString() == "" {
		diags.AddError("Incomplete Import Identity",
			fmt.Sprintf("Both %s and %s must be set in the import identity.", c.parentAttr, c.childAttr))
	}
	return parent.ValueString(), child.ValueString(), diags
}
