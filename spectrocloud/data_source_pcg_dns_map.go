package spectrocloud

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

var (
	_ datasource.DataSource              = &pcgDNSMapDataSource{}
	_ datasource.DataSourceWithConfigure = &pcgDNSMapDataSource{}
)

// NewPCGDNSMapDataSource returns the spectrocloud_privatecloudgateway_dns_map data source.
func NewPCGDNSMapDataSource() datasource.DataSource {
	return &pcgDNSMapDataSource{}
}

type pcgDNSMapDataSource struct {
	frameworkDataSource
}

type pcgDNSMapDataSourceModel struct {
	ID                    types.String `tfsdk:"id"`
	SearchDomainName      types.String `tfsdk:"search_domain_name"`
	Network               types.String `tfsdk:"network"`
	DataCenter            types.String `tfsdk:"data_center"`
	PrivateCloudGatewayID types.String `tfsdk:"private_cloud_gateway_id"`
}

func (d *pcgDNSMapDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_privatecloudgateway_dns_map"
}

func (d *pcgDNSMapDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for looking up private cloud gateway DNS mappings.",
		Attributes: map[string]schema.Attribute{
			// The SDK v2 provider added `id` to every schema, as optional and computed.
			"id": schema.StringAttribute{
				Optional: true,
				Computed: true,
			},
			"search_domain_name": schema.StringAttribute{
				Required:    true,
				Description: "The domain name used for DNS search queries within the private cloud.",
			},
			"network": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The network to which the private cloud gateway is mapped.",
			},
			"data_center": schema.StringAttribute{
				Computed:    true,
				Description: "The data center in which the private cloud resides.",
			},
			"private_cloud_gateway_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the private cloud gateway.",
			},
		},
	}
}

func (d *pcgDNSMapDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *pcgDNSMapDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg pcgDNSMapDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	pcgUID := cfg.PrivateCloudGatewayID.ValueString()
	name := cfg.SearchDomainName.ValueString()
	network := cfg.Network.ValueString()

	mappings, err := d.client("tenant").GetVsphereDNSMappingsByPCGId(pcgUID)
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	if len(mappings.Items) == 0 {
		// The SDK v2 data source reported this as an error and used the DNS name, not the gateway, in the message.
		resp.Diagnostics.AddError(fmt.Sprintf("ResourceNotFound: No DNS Mapping identified in private_cloud_gateway_id - `%s`", name), "")
		return
	}

	var matches []*models.V1VsphereDNSMapping
	for _, m := range mappings.Items {
		if m.Spec == nil || m.Spec.DNSName == nil || name != *m.Spec.DNSName {
			continue
		}
		if network == "" || (m.Spec.Network != nil && network == *m.Spec.Network) {
			matches = append(matches, m)
		}
	}

	var match *models.V1VsphereDNSMapping
	switch {
	case len(matches) == 0:
		resp.Diagnostics.AddError(fmt.Sprintf("error: No DNS Map identified for name `%s` and network `%s`. Kindly re-try with up valid `name` and `network`", name, network), "")
		return
	case len(matches) == 1:
		match = matches[0]
	case network == "":
		resp.Diagnostics.AddError(fmt.Sprintf("error: more than 1 DNS Mapping identified for name `%s`. Kindly try setting up `network` and try again", name), "")
		return
	default:
		// Several mappings share the name and network; the last one is used.
		match = matches[len(matches)-1]
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &pcgDNSMapDataSourceModel{
		ID:                    types.StringValue(match.Metadata.UID),
		SearchDomainName:      types.StringPointerValue(match.Spec.DNSName),
		Network:               types.StringPointerValue(match.Spec.Network),
		DataCenter:            types.StringPointerValue(match.Spec.Datacenter),
		PrivateCloudGatewayID: types.StringPointerValue(match.Spec.PrivateGatewayUID),
	})...)
}
