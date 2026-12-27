package spectrocloud

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/terraform-provider-spectrocloud/spectrocloud/constants"
)

var (
	_ resource.Resource                = &pcgIPPoolResource{}
	_ resource.ResourceWithConfigure   = &pcgIPPoolResource{}
	_ resource.ResourceWithImportState = &pcgIPPoolResource{}
)

const (
	pcgIPPoolOperationTimeout = 10 * time.Minute
	defaultIPPoolPrefix       = 24
)

// NewPCGIPPoolResource returns the spectrocloud_privatecloudgateway_ippool resource.
func NewPCGIPPoolResource() resource.Resource {
	return &pcgIPPoolResource{}
}

type pcgIPPoolResource struct {
	frameworkResource
}

type pcgIPPoolModel struct {
	ID                      types.String   `tfsdk:"id"`
	Name                    types.String   `tfsdk:"name"`
	PrivateCloudGatewayID   types.String   `tfsdk:"private_cloud_gateway_id"`
	NetworkType             types.String   `tfsdk:"network_type"`
	IPStartRange            types.String   `tfsdk:"ip_start_range"`
	IPEndRange              types.String   `tfsdk:"ip_end_range"`
	SubnetCIDR              types.String   `tfsdk:"subnet_cidr"`
	Prefix                  types.Int64    `tfsdk:"prefix"`
	Gateway                 types.String   `tfsdk:"gateway"`
	NameserverAddresses     types.Set      `tfsdk:"nameserver_addresses"`
	NameserverSearchSuffix  types.Set      `tfsdk:"nameserver_search_suffix"`
	RestrictToSingleCluster types.Bool     `tfsdk:"restrict_to_single_cluster"`
	Timeouts                timeouts.Value `tfsdk:"timeouts"`
}

func (r *pcgIPPoolResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_privatecloudgateway_ippool"
}

func (r *pcgIPPoolResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "A Resource to manage IP pools for Private Cloud Gateway.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:      true,
				PlanModifiers: replace,
				Description:   "The name of the IP pool.",
			},
			"private_cloud_gateway_id": schema.StringAttribute{
				Required:      true,
				PlanModifiers: replace,
				Description:   "The ID of the Private Cloud Gateway.",
			},
			"network_type": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{stringvalidator.OneOf("range", "subnet")},
				Description: "The type of network for the IP pool. Allowed values are: `range` and `subnet`.",
			},
			"ip_start_range": schema.StringAttribute{
				Optional:    true,
				Description: "The start IP address of the IP pool. Required if `network_type` is `range`.",
			},
			"ip_end_range": schema.StringAttribute{
				Optional:    true,
				Description: "The end IP address of the IP pool. Required if `network_type` is `range`.",
			},
			"subnet_cidr": schema.StringAttribute{
				Optional:    true,
				Description: "The subnet CIDR of the IP pool. Required if `network_type` is `subnet`.",
			},
			"prefix": schema.Int64Attribute{
				Required:    true,
				Description: "The prefix of the IP pool provided network range or subnet. For example `24` for a `/24` subnet or a range that falls inside a `24` subnet.",
			},
			"gateway": schema.StringAttribute{
				Required:    true,
				Description: "The network gateway IP address for the IP pool. Typically, this is the default network gateway for the subnet.",
			},
			"nameserver_addresses": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Description: "The list of nameserver IP addresses for the IP pool.",
			},
			"nameserver_search_suffix": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Description: "The list of nameserver search suffixes for the IP pool. For example, `example.org`.",
			},
			"restrict_to_single_cluster": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Restrict the IP pool to a single cluster. If set to `true`, the IP pool is restricted to a single cluster. We recommend setting this to `true` for production environments and creating separate IP pools for each cluster.",
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *pcgIPPoolResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// refreshedOptionals lists the optional attributes Read refreshes from Palette.
func (m pcgIPPoolModel) refreshedOptionals() map[string]attr.Value {
	return map[string]attr.Value{
		"ip_start_range":           m.IPStartRange,
		"ip_end_range":             m.IPEndRange,
		"subnet_cidr":              m.SubnetCIDR,
		"nameserver_addresses":     m.NameserverAddresses,
		"nameserver_search_suffix": m.NameserverSearchSuffix,
	}
}

func toIPPool(ctx context.Context, m pcgIPPoolModel, uid string) (*models.V1IPPoolInputEntity, diag.Diagnostics) {
	prefix := m.Prefix.ValueInt64()
	if prefix > constants.Int32MaxValue {
		// This should not happen in practice as prefix is typically 0-32 for CIDR notation
		prefix = defaultIPPoolPrefix // Default to /24 if out of range
	}

	pool := &models.V1Pool{
		Gateway:    m.Gateway.ValueString(),
		Nameserver: &models.V1Nameserver{},
		Prefix:     SafeInt32(int(prefix)),
	}
	if m.NetworkType.ValueString() == "range" {
		pool.Start = m.IPStartRange.ValueString()
		pool.End = m.IPEndRange.ValueString()
	} else {
		pool.Subnet = m.SubnetCIDR.ValueString()
	}

	addresses, diags := stringsFromSet(ctx, m.NameserverAddresses)
	search, d := stringsFromSet(ctx, m.NameserverSearchSuffix)
	diags.Append(d...)
	pool.Nameserver.Addresses = append(make([]string, 0, len(addresses)), addresses...)
	pool.Nameserver.Search = append(make([]string, 0, len(search)), search...)

	return &models.V1IPPoolInputEntity{
		Metadata: &models.V1ObjectMeta{
			Name: m.Name.ValueString(),
			UID:  uid,
		},
		Spec: &models.V1IPPoolInputEntitySpec{
			Pool:                    pool,
			RestrictToSingleCluster: m.RestrictToSingleCluster.ValueBool(),
		},
	}, diags
}

// flattenIPPool refreshes the attributes from Palette.
func flattenIPPool(ctx context.Context, m *pcgIPPoolModel, explicit explicitEmpty, pool *models.V1IPPoolEntity) diag.Diagnostics {
	var diags diag.Diagnostics
	if pool.Metadata != nil {
		m.Name = types.StringValue(pool.Metadata.Name)
	}
	if pool.Spec == nil || pool.Spec.Pool == nil {
		return diags
	}
	p := pool.Spec.Pool
	m.Gateway = types.StringValue(p.Gateway)
	m.Prefix = types.Int64Value(int64(p.Prefix))
	m.RestrictToSingleCluster = types.BoolValue(pool.Spec.RestrictToSingleCluster)

	if len(p.Subnet) > 0 {
		m.SubnetCIDR = explicit.refreshString("subnet_cidr", m.SubnetCIDR, p.Subnet)
	} else {
		m.IPStartRange = explicit.refreshString("ip_start_range", m.IPStartRange, p.Start)
		m.IPEndRange = explicit.refreshString("ip_end_range", m.IPEndRange, p.End)
	}

	var addresses, search []string
	if p.Nameserver != nil {
		addresses, search = p.Nameserver.Addresses, p.Nameserver.Search
	}
	var d diag.Diagnostics
	m.NameserverAddresses, d = explicit.refreshStringSet(ctx, "nameserver_addresses", m.NameserverAddresses, addresses)
	diags.Append(d...)
	m.NameserverSearchSuffix, d = explicit.refreshStringSet(ctx, "nameserver_search_suffix", m.NameserverSearchSuffix, search)
	diags.Append(d...)
	return diags
}

func (r *pcgIPPoolResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan pcgIPPoolModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, pcgIPPoolOperationTimeout)
	resp.Diagnostics.Append(diags...)

	pool, diags := toIPPool(ctx, plan, "")
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	uid, err := r.client(tenantString).CreateIPPool(plan.PrivateCloudGatewayID.ValueString(), pool)
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *pcgIPPoolResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state pcgIPPoolModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	pool, err := r.client(tenantString).GetIPPool(state.PrivateCloudGatewayID.ValueString(), state.ID.ValueString())
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	if pool == nil {
		// Deleted - Terraform will recreate it
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(flattenIPPool(ctx, &state, loadExplicitEmpty(ctx, req.Private), pool)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *pcgIPPoolResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state pcgIPPoolModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, pcgIPPoolOperationTimeout)
	resp.Diagnostics.Append(diags...)

	pool, diags := toIPPool(ctx, plan, state.ID.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// A failed update returns without saving, so Terraform keeps the prior state.
	if err := r.client(tenantString).UpdateIPPool(plan.PrivateCloudGatewayID.ValueString(), state.ID.ValueString(), pool); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *pcgIPPoolResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state pcgIPPoolModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, pcgIPPoolOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.client(tenantString).DeleteIPPool(state.PrivateCloudGatewayID.ValueString(), state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState imports an IP pool with the ID "<pcg id or name>:<ip pool id or name>". State only gets the
// identifying attributes; the Read that follows fills in the rest.
func (r *pcgIPPoolResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client(tenantString)
	if req.ID == "" {
		resp.Diagnostics.AddError("IP pool import ID is required", "")
		return
	}
	parts := strings.Split(req.ID, ":")
	if len(parts) != 2 {
		resp.Diagnostics.AddError(fmt.Sprintf("invalid import ID format. Expected pcg_id_or_name:ip_pool_id_or_name, got: %s", req.ID), "")
		return
	}
	pcgUID, err := resolvePCGUID(c, parts[0])
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}

	// Resolve IP pool: try by ID first, then by name
	ipPool, err := c.GetIPPool(pcgUID, parts[1])
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve IP pool: %v", err), "")
		return
	}
	if ipPool == nil {
		ipPool, err = c.GetIPPoolByName(pcgUID, parts[1])
		if err != nil {
			resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve IP pool by name or id '%s': %v", parts[1], err), "")
			return
		}
		if ipPool == nil {
			resp.Diagnostics.AddError(fmt.Sprintf("IP pool not found for name or id: %s", parts[1]), "")
			return
		}
	}
	if ipPool.Metadata == nil || ipPool.Metadata.UID == "" {
		resp.Diagnostics.AddError("resolved IP pool has no UID", "")
		return
	}

	// Set the network type based on the pool configuration
	networkType := "range" // default
	if ipPool.Spec != nil && ipPool.Spec.Pool != nil && len(ipPool.Spec.Pool.Subnet) > 0 {
		networkType = "subnet"
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), ipPool.Metadata.UID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("private_cloud_gateway_id"), pcgUID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), ipPool.Metadata.Name)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("network_type"), networkType)...)
}
