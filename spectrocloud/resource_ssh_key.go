package spectrocloud

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client/herr"
)

var (
	_ resource.Resource                = &sshKeyResource{}
	_ resource.ResourceWithConfigure   = &sshKeyResource{}
	_ resource.ResourceWithImportState = &sshKeyResource{}
)

const sshKeyOperationTimeout = 10 * time.Minute

// NewSSHKeyResource returns the spectrocloud_ssh_key resource.
func NewSSHKeyResource() resource.Resource {
	return &sshKeyResource{}
}

type sshKeyResource struct {
	frameworkResource
}

type sshKeyModel struct {
	ID       types.String   `tfsdk:"id"`
	Name     types.String   `tfsdk:"name"`
	SSHKey   types.String   `tfsdk:"ssh_key"`
	Context  types.String   `tfsdk:"context"`
	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

func (r *sshKeyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ssh_key"
}

func (r *sshKeyResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "The SSH key resource allows you to manage SSH keys in Palette.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the SSH key resource.",
			},
			"ssh_key": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The SSH key value. This is the public key that will be used to access the cluster. Must be in the [Authorized Keys](https://www.ssh.com/academy/ssh/authorized-keys-openssh#format-of-the-authorized-keys-file) format, such as `ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQDZ...`",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString("project"),
				Validators: []validator.String{stringvalidator.OneOf("project", "tenant")},
				Description: "The context of the cluster profile. Allowed values are `project` or `tenant`. " +
					"Default value is `project`. " + PROJECT_NAME_NUANCE,
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *sshKeyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func toSSHKey(m sshKeyModel) *models.V1UserAssetSSH {
	return &models.V1UserAssetSSH{
		Metadata: &models.V1ObjectMeta{Name: m.Name.ValueString()},
		Spec:     &models.V1UserAssetSSHSpec{PublicKey: m.SSHKey.ValueString()},
	}
}

func (r *sshKeyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan sshKeyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, sshKeyOperationTimeout)
	resp.Diagnostics.Append(diags...)

	uid, err := r.client(plan.Context.ValueString()).CreateSSHKey(toSSHKey(plan))
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sshKeyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state sshKeyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}

	sshKey, err := r.client(state.Context.ValueString()).GetSSHKey(state.ID.ValueString())
	if err != nil {
		if herr.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		log.Printf("[DEBUG] Received error: %#v", err)
		addAPIError(&resp.Diagnostics, err)
		return
	}
	if sshKey == nil {
		// Deleted - Terraform will recreate it
		resp.State.RemoveResource(ctx)
		return
	}
	state.Name = types.StringValue(sshKey.Metadata.Name)
	state.SSHKey = types.StringValue(sshKey.Spec.PublicKey)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *sshKeyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state sshKeyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, sshKeyOperationTimeout)
	resp.Diagnostics.Append(diags...)

	// A failed update returns without saving, so Terraform keeps the prior state.
	if err := r.client(plan.Context.ValueString()).UpdateSSHKey(state.ID.ValueString(), toSSHKey(plan)); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sshKeyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state sshKeyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, sshKeyOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.client(state.Context.ValueString()).DeleteSSHKey(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState accepts `id_or_name` or `id_or_name:context`, where id_or_name is the UID or the name of the SSH
// key and the context defaults to project. The other context is tried when the key is not in the given one.
// The ssh_key itself is read afterwards, from Palette.
func (r *sshKeyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	sshKey, resCtx, err := r.findSSHKeyForImport(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), sshKey.Metadata.Name)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("context"), resCtx)...)
	// Always the UID, so that importing by name gives a stable resource id.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), sshKey.Metadata.UID)...)
}

func (r *sshKeyResource) findSSHKeyForImport(importID string) (*models.V1UserAssetSSH, string, error) {
	if importID == "" {
		return nil, "", fmt.Errorf("SSH key import ID is required")
	}
	parts := strings.Split(importID, ":")
	resCtx := "project"
	idOrName := parts[0]
	if len(parts) > 1 {
		resCtx = parts[len(parts)-1]
	}
	if len(parts) > 2 {
		return nil, "", fmt.Errorf("invalid import ID format. Expected 'id_or_name' or 'id_or_name:context', got: %s", importID)
	}
	if resCtx != "project" && resCtx != "tenant" {
		return nil, "", fmt.Errorf("invalid context '%s'. Expected 'project' or 'tenant'", resCtx)
	}

	// Try the specified context first: by UID, then by name.
	c := r.client(resCtx)
	sshKey, err := c.GetSSHKey(idOrName)
	if err != nil && !herr.IsNotFound(err) {
		return nil, "", fmt.Errorf("unable to retrieve SSH key '%s': %w", idOrName, err)
	}
	if err == nil && sshKey != nil {
		return sshKey, resCtx, nil
	}
	sshKey, err = c.GetSSHKeyByName(idOrName)
	if err != nil {
		return nil, "", fmt.Errorf("unable to retrieve SSH key by name '%s': %w", idOrName, err)
	}
	if sshKey != nil {
		return sshKey, resCtx, nil
	}

	// Then the other context.
	otherContext := "tenant"
	if resCtx == "tenant" {
		otherContext = "project"
	}
	c = r.client(otherContext)
	sshKey, err = c.GetSSHKey(idOrName)
	if err != nil && !herr.IsNotFound(err) {
		return nil, "", fmt.Errorf("unable to retrieve SSH key '%s': %w", idOrName, err)
	}
	if err == nil && sshKey != nil {
		return sshKey, otherContext, nil
	}
	sshKey, err = c.GetSSHKeyByName(idOrName)
	if err != nil {
		return nil, "", fmt.Errorf("unable to retrieve SSH key by name '%s': %w", idOrName, err)
	}
	if sshKey == nil {
		return nil, "", fmt.Errorf("SSH key with id or name '%s' not found in either project or tenant context", idOrName)
	}
	return sshKey, otherContext, nil
}
