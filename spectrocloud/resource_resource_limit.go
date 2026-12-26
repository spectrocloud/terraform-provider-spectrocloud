package spectrocloud

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
)

var (
	_ resource.Resource                = &resourceLimitResource{}
	_ resource.ResourceWithConfigure   = &resourceLimitResource{}
	_ resource.ResourceWithImportState = &resourceLimitResource{}
)

const (
	resourceLimitID               = "default-resource-limit-id"
	resourceLimitOperationTimeout = 10 * time.Minute
)

// NewResourceLimitResource returns the spectrocloud_resource_limit resource.
func NewResourceLimitResource() resource.Resource {
	return &resourceLimitResource{}
}

type resourceLimitResource struct {
	frameworkResource
}

// resourceLimitAttribute describes one limit attribute of the resource: an optional number
// between 1 and max, which is the default when it is not configured. The API kind of each
// attribute is in KindToFieldMapping.
type resourceLimitAttribute struct {
	name        string
	defaultVal  int64
	max         int64
	description string
}

var resourceLimitAttributes = []resourceLimitAttribute{
	{"alert", 100, 10000, "The maximum number of alerts that can be created. Must be between 1 and 10,000."},
	{"api_keys", 20, 10000, "The maximum number of API keys that can be generated. Must be between 1 and 10,000."},
	{"application_deployment", 100, 10000, "The maximum number of application deployments allowed. Must be between 1 and 10,000."},
	{"application_profile", 100, 10000, "The maximum number of application profiles that can be configured. Must be between 1 and 10,000."},
	{"certificate", 20, 10000, "The maximum number of certificates that can be managed. Must be between 1 and 10,000."},
	{"cloud_account", 200, 10000, "The maximum number of cloud accounts that can be added. Must be between 1 and 10,000."},
	{"cluster_group", 100, 10000, "The maximum number of cluster groups that can be created. Must be between 1 and 10,000."},
	{"cluster_profile", 200, 10000, "The maximum number of cluster profiles that can be configured. Must be between 1 and 10,000."},
	{"appliance", 200, 50000, "The maximum number of appliances that can be managed. Must be between 1 and 50,000."},
	{"appliance_token", 200, 10000, "The maximum number of appliance tokens that can be issued. Must be between 1 and 10,000."},
	{"filter", 100, 10000, "The maximum number of filters that can be defined. Must be between 1 and 10,000."},
	{"location", 100, 10000, "The maximum number of locations that can be configured. Must be between 1 and 10,000."},
	{"macro", 200, 10000, "The maximum number of macros that can be created. Must be between 1 and 10,000."},
	{"private_gateway", 50, 10000, "The maximum number of private gateways that can be managed. Must be between 1 and 10,000."},
	{"project", 50, 10000, "The maximum number of projects that can be created. Must be between 1 and 10,000."},
	{"registry", 50, 10000, "The maximum number of registries that can be configured. Must be between 1 and 10,000."},
	{"role", 100, 10000, "The maximum number of roles that can be assigned. Must be between 1 and 10,000."},
	{"cluster", 10000, 50000, "The maximum number of clusters that can be created. Must be between 1 and 50,000."},
	{"ssh_key", 300, 10000, "The maximum number of SSH keys that can be managed. Must be between 1 and 10,000."},
	{"team", 100, 10000, "The maximum number of teams that can be created. Must be between 1 and 10,000."},
	{"user", 300, 10000, "The maximum number of users that can be added. Must be between 1 and 10,000."},
	{"workspace", 50, 10000, "The maximum number of workspaces that can be created. Must be between 1 and 10,000."},
}

func (r *resourceLimitResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_resource_limit"
}

func (r *resourceLimitResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attributes := map[string]schema.Attribute{"id": resourceIDAttribute()}
	for _, a := range resourceLimitAttributes {
		attributes[a.name] = schema.Int64Attribute{
			Optional:    true,
			Computed:    true,
			Default:     int64default.StaticInt64(a.defaultVal),
			Validators:  []validator.Int64{int64validator.Between(1, a.max)},
			Description: a.description,
		}
	}
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "Resource for managing tenant-wide Palette object quota limits in Spectro Cloud.",
		Attributes:  attributes,
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *resourceLimitResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

var KindToFieldMapping = []struct {
	Kind    models.V1ResourceLimitType
	Field   string
	Default int64
}{
	{models.V1ResourceLimitTypeAlert, "alert", 100},
	{models.V1ResourceLimitTypeAPIKey, "api_keys", 20},
	{models.V1ResourceLimitTypeAppdeployment, "application_deployment", 100},
	{models.V1ResourceLimitTypeAppprofile, "application_profile", 100},
	{models.V1ResourceLimitTypeCertificate, "certificate", 20},
	{models.V1ResourceLimitTypeCloudaccount, "cloud_account", 200},
	{models.V1ResourceLimitTypeClustergroup, "cluster_group", 100},
	{models.V1ResourceLimitTypeClusterprofile, "cluster_profile", 200},
	{models.V1ResourceLimitTypeEdgehost, "appliance", 200},
	{models.V1ResourceLimitTypeEdgetoken, "appliance_token", 200},
	{models.V1ResourceLimitTypeFilter, "filter", 100},
	{models.V1ResourceLimitTypeLocation, "location", 100},
	{models.V1ResourceLimitTypeMacro, "macro", 200},
	{models.V1ResourceLimitTypePrivategateway, "private_gateway", 50},
	{models.V1ResourceLimitTypeProject, "project", 50},
	{models.V1ResourceLimitTypeRegistry, "registry", 50},
	{models.V1ResourceLimitTypeRole, "role", 400},
	{models.V1ResourceLimitTypeSpectrocluster, "cluster", 1000},
	{models.V1ResourceLimitTypeSshkey, "ssh_key", 300},
	{models.V1ResourceLimitTypeTeam, "team", 100},
	{models.V1ResourceLimitTypeUser, "user", 300},
	{models.V1ResourceLimitTypeWorkspace, "workspace", 50},
}

// attributeGetter is implemented by the plan and the state.
type attributeGetter interface {
	GetAttribute(ctx context.Context, p path.Path, target interface{}) diag.Diagnostics
}

// resourceLimitsFromModel returns the limit of every attribute, by attribute name.
func resourceLimitsFromModel(ctx context.Context, from attributeGetter) (map[string]int64, diag.Diagnostics) {
	var diags diag.Diagnostics
	limits := make(map[string]int64, len(KindToFieldMapping))
	for _, mapping := range KindToFieldMapping {
		var v types.Int64
		diags.Append(from.GetAttribute(ctx, path.Root(mapping.Field), &v)...)
		limits[mapping.Field] = v.ValueInt64()
	}
	return limits, diags
}

func toResourceLimits(limits map[string]int64) *models.V1TenantResourceLimitsEntity {
	resourceLimit := make([]*models.V1TenantResourceLimitEntity, len(KindToFieldMapping))
	for i, mapping := range KindToFieldMapping {
		resourceLimit[i] = &models.V1TenantResourceLimitEntity{Kind: mapping.Kind, Limit: limits[mapping.Field]}
	}
	return &models.V1TenantResourceLimitsEntity{Resources: resourceLimit}
}

// toResourceDefaultLimits are the limits a destroy resets the tenant to.
func toResourceDefaultLimits() *models.V1TenantResourceLimitsEntity {
	resourceLimit := make([]*models.V1TenantResourceLimitEntity, len(KindToFieldMapping))
	for i, limit := range KindToFieldMapping {
		resourceLimit[i] = &models.V1TenantResourceLimitEntity{Kind: limit.Kind, Limit: limit.Default}
	}
	return &models.V1TenantResourceLimitsEntity{Resources: resourceLimit}
}

// resourceLimitsFromAPI returns the limits Palette reports by attribute name. A kind that Palette
// does not report is not in the result, and its attribute keeps its value.
func resourceLimitsFromAPI(resourceLimits *models.V1TenantResourceLimits) map[string]int64 {
	kindToField := make(map[models.V1ResourceLimitType]string, len(KindToFieldMapping))
	for _, mapping := range KindToFieldMapping {
		kindToField[mapping.Kind] = mapping.Field
	}
	limits := map[string]int64{}
	for _, limit := range resourceLimits.Resources {
		if field, exists := kindToField[limit.Kind]; exists {
			limits[field] = limit.Limit
		}
	}
	return limits
}

// apply writes the limits to Palette. The limits cannot be created: it is always an update.
func (r *resourceLimitResource) apply(limits *models.V1TenantResourceLimitsEntity) error {
	c := r.client(tenantString)
	tenantUID, err := c.GetTenantUID()
	if err != nil {
		return err
	}
	return c.UpdateResourceLimits(tenantUID, limits)
}

func (r *resourceLimitResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	var operationTimeouts timeouts.Value
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("timeouts"), &operationTimeouts)...)
	limits, diags := resourceLimitsFromModel(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, diags = operationTimeouts.Create(ctx, resourceLimitOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.apply(toResourceLimits(limits)); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	// Every attribute is known in the plan, so it is the state.
	resp.State.Raw = req.Plan.Raw
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), resourceLimitID)...)
}

func (r *resourceLimitResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}

	c := r.client(tenantString)
	tenantUID, err := c.GetTenantUID()
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	apiLimits, err := c.GetResourceLimits(tenantUID)
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	// handling case for cross-plane for singleton resource
	if id.ValueString() != resourceLimitID {
		resp.State.RemoveResource(ctx)
		return
	}
	for field, limit := range resourceLimitsFromAPI(apiLimits) {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(field), limit)...)
	}
}

func (r *resourceLimitResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	var operationTimeouts timeouts.Value
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("timeouts"), &operationTimeouts)...)
	limits, diags := resourceLimitsFromModel(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, diags = operationTimeouts.Update(ctx, resourceLimitOperationTimeout)
	resp.Diagnostics.Append(diags...)

	// A failed update returns without saving, so Terraform keeps the prior state.
	if err := r.apply(toResourceLimits(limits)); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	resp.State.Raw = req.Plan.Raw
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), resourceLimitID)...)
}

// Delete resets the limits to the defaults, since the base resource limits cannot be deleted.
func (r *resourceLimitResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	var operationTimeouts timeouts.Value
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("timeouts"), &operationTimeouts)...)
	_, diags := operationTimeouts.Delete(ctx, resourceLimitOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.apply(toResourceDefaultLimits()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState imports the resource limits of the tenant by tenant UID or organization name.
func (r *resourceLimitResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	r.importTenantSingleton(ctx, req, resp, resourceLimitID)
}
