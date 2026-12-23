package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

var (
	_ datasource.DataSource              = &sshKeyDataSource{}
	_ datasource.DataSourceWithConfigure = &sshKeyDataSource{}
)

// defaultSSHKeyContext is the context used when none is configured. Data source
// schemas in the Framework have no Default, so it is applied in Read.
const defaultSSHKeyContext = "project"

// NewSSHKeyDataSource returns the spectrocloud_ssh_key data source.
func NewSSHKeyDataSource() datasource.DataSource {
	return &sshKeyDataSource{}
}

type sshKeyDataSource struct {
	frameworkDataSource
}

type sshKeyDataSourceModel struct {
	ID      types.String `tfsdk:"id"`
	Name    types.String `tfsdk:"name"`
	SSHKey  types.String `tfsdk:"ssh_key"`
	Context types.String `tfsdk:"context"`
}

func (d *sshKeyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ssh_key"
}

func (d *sshKeyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The SSH key data source allows you to retrieve information about SSH keys in Palette.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Optional:    true,
				Description: "The Id of the SSH key resource.",
				Validators:  []validator.String{stringvalidator.ConflictsWith(path.MatchRoot("name"))},
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Optional:    true,
				Description: "The name of the SSH key resource.",
			},
			"ssh_key": schema.StringAttribute{
				Computed:    true,
				Sensitive:   true,
				Description: "The SSH key value. This is the public key that was uploaded to Palette.",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Validators: []validator.String{stringvalidator.OneOf("project", "tenant")},
				Description: "The context of the cluster profile. Allowed values are `project` or `tenant`. " +
					"Default value is `project`. " + PROJECT_NAME_NUANCE,
			},
		},
	}
}

func (d *sshKeyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *sshKeyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg sshKeyDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	sshKeyContext := defaultSSHKeyContext
	if !cfg.Context.IsNull() {
		sshKeyContext = cfg.Context.ValueString()
	}
	c := d.client(sshKeyContext)

	var sshKey *models.V1UserAssetSSH
	var err error
	switch id, name := cfg.ID.ValueString(), cfg.Name.ValueString(); {
	case id != "":
		sshKey, err = c.GetSSHKey(id)
	case name != "":
		sshKey, err = c.GetSSHKeyByName(name)
	default:
		resp.Diagnostics.AddError("Missing SSH key identifier", "Set `name` or `id` to look up an SSH key.")
		return
	}
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	if sshKey == nil {
		noResult(ctx, resp)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &sshKeyDataSourceModel{
		ID:      types.StringValue(sshKey.Metadata.UID),
		Name:    types.StringValue(sshKey.Metadata.Name),
		SSHKey:  types.StringValue(sshKey.Spec.PublicKey),
		Context: types.StringValue(sshKeyContext),
	})...)
}
