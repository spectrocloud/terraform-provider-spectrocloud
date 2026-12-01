package spectrocloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &clusterConfigTemplateDataSource{}
	_ datasource.DataSourceWithConfigure = &clusterConfigTemplateDataSource{}
)

// defaultConfigContext is the context used when none is configured. Data source
// schemas in the Framework have no Default, so it is applied in Read.
const defaultConfigContext = "project"

var (
	templateVariableType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"name":            types.StringType,
		"value":           types.StringType,
		"assign_strategy": types.StringType,
		"cluster_ids":     types.SetType{ElemType: types.StringType},
	}}
	templateProfileType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":        types.StringType,
		"variables": types.SetType{ElemType: templateVariableType},
	}}
	templatePolicyType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":   types.StringType,
		"kind": types.StringType,
	}}
	templateClusterType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"cluster_uid": types.StringType,
		"name":        types.StringType,
	}}
)

// NewClusterConfigTemplateDataSource returns the spectrocloud_cluster_config_template data source.
func NewClusterConfigTemplateDataSource() datasource.DataSource {
	return &clusterConfigTemplateDataSource{}
}

type clusterConfigTemplateDataSource struct {
	frameworkDataSource
}

func (d *clusterConfigTemplateDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster_config_template"
}

func (d *clusterConfigTemplateDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Data source for retrieving information about a cluster config template.",
		Attributes: map[string]schema.Attribute{
			// The SDK v2 provider added `id` to every schema, as optional and computed.
			"id": schema.StringAttribute{
				Optional: true,
				Computed: true,
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the cluster config template.",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Validators: []validator.String{stringvalidator.OneOf("project", "tenant")},
				Description: "The context of the cluster config template. Allowed values are `project` or `tenant`. " +
					"Default value is `project`. " + PROJECT_NAME_NUANCE,
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the cluster config template.",
			},
			"tags": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Set of tag strings assigned to the cluster config template.",
			},
			"cloud_type": schema.StringAttribute{
				Computed:    true,
				Description: "The cloud type for the cluster template.",
			},
			"cluster_profile": schema.SetAttribute{
				Computed:    true,
				ElementType: templateProfileType,
				Description: "Set of cluster profile references.",
			},
			"policy": schema.ListAttribute{
				Computed:    true,
				ElementType: templatePolicyType,
				Description: "List of policy references.",
			},
			"attached_cluster": schema.ListAttribute{
				Computed:    true,
				ElementType: templateClusterType,
				Description: "List of clusters attached to this template.",
			},
			"execution_state": schema.StringAttribute{
				Computed:    true,
				Description: "Current execution state of the cluster template. Possible values: `Pending`, `Applied`, `Failed`, `PartiallyApplied`.",
			},
		},
	}
}

func (d *clusterConfigTemplateDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configure(req, resp)
}

func (d *clusterConfigTemplateDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var name, configContext types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("name"), &name)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("context"), &configContext)...)
	if resp.Diagnostics.HasError() || !d.providerConfigured(&resp.Diagnostics) {
		return
	}

	templateContext := defaultConfigContext
	if !configContext.IsNull() {
		templateContext = configContext.ValueString()
	}
	c := d.client(templateContext)

	summary, err := c.GetClusterConfigTemplateByName(name.ValueString())
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}
	template, err := c.GetClusterConfigTemplate(summary.Metadata.UID)
	if err != nil {
		readFailed(ctx, resp, err)
		return
	}

	values := map[string]interface{}{
		"id":      template.Metadata.UID,
		"name":    template.Metadata.Name,
		"context": templateContext,
		"tags":    flattenTags(template.Metadata.Labels),
	}
	// The description is kept in an annotation.
	if description, found := template.Metadata.Annotations["description"]; found {
		values["description"] = description
	}
	if template.Spec != nil {
		values["cloud_type"] = template.Spec.CloudType
		values["cluster_profile"] = flattenClusterTemplateProfiles(template.Spec.Profiles)
		values["policy"] = flattenClusterTemplatePolicies(template.Spec.Policies)
		values["attached_cluster"] = flattenAttachedClusters(template.Spec.Clusters)
	}
	if template.Status != nil {
		values["execution_state"] = template.Status.State
	}
	resp.Diagnostics.Append(setStateFromMap(ctx, &resp.State, values)...)
}
