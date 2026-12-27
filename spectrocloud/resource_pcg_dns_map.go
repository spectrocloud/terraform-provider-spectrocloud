package spectrocloud

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
)

var (
	_ resource.Resource                = &pcgDNSMapResource{}
	_ resource.ResourceWithConfigure   = &pcgDNSMapResource{}
	_ resource.ResourceWithImportState = &pcgDNSMapResource{}
)

const pcgDNSMapOperationTimeout = 10 * time.Minute

// NewPCGDNSMapResource returns the spectrocloud_privatecloudgateway_dns_map resource.
func NewPCGDNSMapResource() resource.Resource {
	return &pcgDNSMapResource{}
}

type pcgDNSMapResource struct {
	frameworkResource
}

type pcgDNSMapModel struct {
	ID                    types.String   `tfsdk:"id"`
	PrivateCloudGatewayID types.String   `tfsdk:"private_cloud_gateway_id"`
	SearchDomainName      types.String   `tfsdk:"search_domain_name"`
	DataCenter            types.String   `tfsdk:"data_center"`
	Network               types.String   `tfsdk:"network"`
	Timeouts              timeouts.Value `tfsdk:"timeouts"`
}

func (r *pcgDNSMapResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_privatecloudgateway_dns_map"
}

func (r *pcgDNSMapResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "This resource allows for the management of DNS mappings for private cloud gateways. This helps ensure proper DNS resolution for resources within the private cloud environment.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"private_cloud_gateway_id": schema.StringAttribute{
				Required:      true,
				PlanModifiers: replace,
				Description:   "The ID of the Private Cloud Gateway.",
			},
			"search_domain_name": schema.StringAttribute{
				Required: true,
				Validators: []validator.String{stringvalidator.RegexMatches(
					regexp.MustCompile(`^([a-zA-Z0-9-]+\.)+[a-zA-Z]{2,}$`),
					"must be a valid domain name",
				)},
				Description: "The domain name used for DNS search queries within the private cloud.",
			},
			"data_center": schema.StringAttribute{
				Required:      true,
				PlanModifiers: replace,
				Description:   "The data center in which the private cloud resides.",
			},
			"network": schema.StringAttribute{
				Required:      true,
				PlanModifiers: replace,
				Description:   "The network to which the private cloud gateway is mapped.",
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *pcgDNSMapResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

func toDNSMap(m pcgDNSMapModel) *models.V1VsphereDNSMapping {
	return &models.V1VsphereDNSMapping{
		Metadata: &models.V1ObjectMeta{
			Name: m.SearchDomainName.ValueString(),
		},
		Spec: &models.V1VsphereDNSMappingSpec{
			Datacenter:        StringPtr(m.DataCenter.ValueString()),
			DNSName:           StringPtr(m.SearchDomainName.ValueString()),
			Network:           StringPtr(m.Network.ValueString()),
			PrivateGatewayUID: StringPtr(m.PrivateCloudGatewayID.ValueString()),
			// UI doesn't send network_url may need to enable in the future.
			// NetworkURL:        "",
		},
	}
}

// flattenDNSMap sets the attributes Palette reports; an attribute it reports empty is left as it is.
func flattenDNSMap(m *pcgDNSMapModel, dnsMap *models.V1VsphereDNSMapping) {
	if dnsMap == nil || dnsMap.Spec == nil {
		return
	}
	set := func(dst *types.String, v *string) {
		if v != nil && *v != "" {
			*dst = types.StringValue(*v)
		}
	}
	set(&m.SearchDomainName, dnsMap.Spec.DNSName)
	set(&m.DataCenter, dnsMap.Spec.Datacenter)
	set(&m.Network, dnsMap.Spec.Network)
	set(&m.PrivateCloudGatewayID, dnsMap.Spec.PrivateGatewayUID)
}

func (r *pcgDNSMapResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan pcgDNSMapModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, pcgDNSMapOperationTimeout)
	resp.Diagnostics.Append(diags...)

	uid, err := r.client(tenantString).CreateVsphereDNSMap(toDNSMap(plan))
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *pcgDNSMapResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state pcgDNSMapModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	dnsMap, err := r.client(tenantString).GetVsphereDNSMap(state.ID.ValueString())
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	flattenDNSMap(&state, dnsMap)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *pcgDNSMapResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state pcgDNSMapModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, pcgDNSMapOperationTimeout)
	resp.Diagnostics.Append(diags...)

	// A failed update returns without saving, so Terraform keeps the prior state.
	if err := r.client(tenantString).UpdateVsphereDNSMap(state.ID.ValueString(), toDNSMap(plan)); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *pcgDNSMapResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state pcgDNSMapModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, pcgDNSMapOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.client(tenantString).DeleteVsphereDNSMap(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState imports a DNS map with the ID "<pcg id or name>:<dns map id or name>".
func (r *pcgDNSMapResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client(tenantString)
	if req.ID == "" {
		resp.Diagnostics.AddError("DNS map import ID is required", "")
		return
	}
	parts := strings.Split(req.ID, ":")
	if len(parts) != 2 {
		resp.Diagnostics.AddError(fmt.Sprintf("invalid import ID format. Expected pcg_id_or_name:dns_map_id_or_name, got: %s", req.ID), "")
		return
	}
	pcgUID, err := resolvePCGUID(c, parts[0])
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	dnsMap, err := findDNSMap(c, pcgUID, parts[1])
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	if dnsMap.Metadata == nil || dnsMap.Metadata.UID == "" {
		resp.Diagnostics.AddError("resolved DNS map has no UID", "")
		return
	}

	state := pcgDNSMapModel{
		ID:                    types.StringValue(dnsMap.Metadata.UID),
		PrivateCloudGatewayID: types.StringValue(pcgUID),
		SearchDomainName:      types.StringNull(),
		DataCenter:            types.StringNull(),
		Network:               types.StringNull(),
	}
	flattenDNSMap(&state, dnsMap)
	// Palette reports the PCG of the map; the import ID decides which one it is, so it is kept.
	state.PrivateCloudGatewayID = types.StringValue(pcgUID)
	for name, v := range map[string]types.String{
		"id": state.ID, "private_cloud_gateway_id": state.PrivateCloudGatewayID,
		"search_domain_name": state.SearchDomainName, "data_center": state.DataCenter, "network": state.Network,
	} {
		if !v.IsNull() {
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), v)...)
		}
	}
}

// findDNSMap resolves a DNS map of a PCG by UID or by name.
func findDNSMap(c *client.V1Client, pcgUID, idOrName string) (*models.V1VsphereDNSMapping, error) {
	dnsMap, err := c.GetVsphereDNSMap(idOrName)
	if err == nil && dnsMap != nil {
		// Verify DNS map belongs to the resolved PCG (for case pcg_name:dns_map_id)
		if dnsMap.Spec != nil && dnsMap.Spec.PrivateGatewayUID != nil && *dnsMap.Spec.PrivateGatewayUID != pcgUID {
			return nil, fmt.Errorf("DNS map does not belong to the specified private cloud gateway")
		}
		return dnsMap, nil
	}
	// Resolve by name: list DNS maps for this PCG and find by Spec.DNSName or Metadata.Name
	list, listErr := c.GetVsphereDNSMappingsByPCGId(pcgUID)
	if listErr != nil {
		return nil, fmt.Errorf("unable to list DNS maps for private cloud gateway: %w", listErr)
	}
	var matches []*models.V1VsphereDNSMapping
	for _, item := range list.Items {
		if item.Spec != nil && item.Spec.DNSName != nil && *item.Spec.DNSName == idOrName {
			matches = append(matches, item)
		} else if item.Metadata != nil && item.Metadata.Name == idOrName {
			matches = append(matches, item)
		}
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("DNS map not found for name or id: %s", idOrName)
	}
	if len(matches) > 1 {
		return nil, fmt.Errorf("multiple DNS maps match name '%s'; use DNS map ID for import", idOrName)
	}
	return matches[0], nil
}
