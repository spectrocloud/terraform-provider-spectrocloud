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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/api/models"
	"github.com/spectrocloud/palette-sdk-go/client"
)

const (
	StorageProviderAWS   = "aws"
	StorageProviderMinio = "minio"
	StorageProviderGCP   = "gcp"
	StorageProviderAzure = "azure"

	bslOperationTimeout = 10 * time.Minute
)

var (
	_ resource.Resource                = &backupStorageLocationResource{}
	_ resource.ResourceWithConfigure   = &backupStorageLocationResource{}
	_ resource.ResourceWithImportState = &backupStorageLocationResource{}
	_ resource.ResourceWithModifyPlan  = &backupStorageLocationResource{}
)

// NewBackupStorageLocationResource returns the spectrocloud_backup_storage_location resource.
func NewBackupStorageLocationResource() resource.Resource {
	return &backupStorageLocationResource{}
}

type backupStorageLocationResource struct {
	frameworkResource
}

type bslModel struct {
	ID              types.String   `tfsdk:"id"`
	Name            types.String   `tfsdk:"name"`
	StorageProvider types.String   `tfsdk:"storage_provider"`
	Context         types.String   `tfsdk:"context"`
	IsDefault       types.Bool     `tfsdk:"is_default"`
	Region          types.String   `tfsdk:"region"`
	BucketName      types.String   `tfsdk:"bucket_name"`
	CACert          types.String   `tfsdk:"ca_cert"`
	S3              types.List     `tfsdk:"s3"`
	GCP             types.List     `tfsdk:"gcp_storage_config"`
	Azure           types.List     `tfsdk:"azure_storage_config"`
	Timeouts        timeouts.Value `tfsdk:"timeouts"`
}

type bslS3Model struct {
	S3URL            types.String `tfsdk:"s3_url"`
	S3ForcePathStyle types.Bool   `tfsdk:"s3_force_path_style"`
	CredentialType   types.String `tfsdk:"credential_type"`
	AccessKey        types.String `tfsdk:"access_key"`
	SecretKey        types.String `tfsdk:"secret_key"`
	ARN              types.String `tfsdk:"arn"`
	ExternalID       types.String `tfsdk:"external_id"`
}

type bslGCPModel struct {
	ProjectID          types.String `tfsdk:"project_id"`
	GCPJSONCredentials types.String `tfsdk:"gcp_json_credentials"`
}

type bslAzureModel struct {
	ContainerName     types.String `tfsdk:"container_name"`
	StorageName       types.String `tfsdk:"storage_name"`
	StockKeepingUnit  types.String `tfsdk:"stock_keeping_unit"`
	ResourceGroup     types.String `tfsdk:"resource_group"`
	AzureTenantID     types.String `tfsdk:"azure_tenant_id"`
	AzureClientID     types.String `tfsdk:"azure_client_id"`
	SubscriptionID    types.String `tfsdk:"subscription_id"`
	AzureClientSecret types.String `tfsdk:"azure_client_secret"`
}

var bslS3AttrTypes = map[string]attr.Type{
	"s3_url":              types.StringType,
	"s3_force_path_style": types.BoolType,
	"credential_type":     types.StringType,
	"access_key":          types.StringType,
	"secret_key":          types.StringType,
	"arn":                 types.StringType,
	"external_id":         types.StringType,
}

var bslGCPAttrTypes = map[string]attr.Type{
	"project_id":           types.StringType,
	"gcp_json_credentials": types.StringType,
}

var bslAzureAttrTypes = map[string]attr.Type{
	"container_name":      types.StringType,
	"storage_name":        types.StringType,
	"stock_keeping_unit":  types.StringType,
	"resource_group":      types.StringType,
	"azure_tenant_id":     types.StringType,
	"azure_client_id":     types.StringType,
	"subscription_id":     types.StringType,
	"azure_client_secret": types.StringType,
}

func (r *backupStorageLocationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_backup_storage_location"
}

func (r *backupStorageLocationResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// The schema version is kept from SDK v2.
		Version:     2,
		Description: "Resource for managing backup storage locations in Spectro Cloud.",
		Attributes: map[string]schema.Attribute{
			"id": resourceIDAttribute(),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the backup storage location. This is a unique identifier for the backup location.",
			},
			"storage_provider": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(StorageProviderAWS),
				Validators: []validator.String{stringvalidator.OneOf(
					StorageProviderAWS, StorageProviderMinio, StorageProviderGCP, StorageProviderAzure)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description: "The storage location provider for backup storage. Allowed values are `aws` or `minio` or `gcp` or `azure`. " +
					"Default value is `aws`.",
			},
			"context": schema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString("project"),
				Validators: []validator.String{stringvalidator.OneOf("project", "tenant")},
				Description: "The context of the backup storage location. Allowed values are `project` or `tenant`. " +
					"Default value is `project`. " + PROJECT_NAME_NUANCE,
			},
			"is_default": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Specifies if this backup storage location should be used as the default location for storing backups.",
			},
			"region": schema.StringAttribute{
				Optional:    true,
				Description: "The region where the backup storage is located, typically corresponding to the region of the cloud provider. This is relevant for S3 or S3-compatible(minio) storage services.",
			},
			"bucket_name": schema.StringAttribute{
				Optional:    true,
				Description: "The name of the storage bucket where backups are stored. This is relevant for S3 or S3-compatible(minio) or gcp storage services.",
			},
			"ca_cert": schema.StringAttribute{
				Optional:    true,
				Description: "An optional CA certificate used for SSL connections to ensure secure communication with the storage provider. This is relevant for S3 or S3-compatible(minio) storage services.",
			},
		},
		Blocks: map[string]schema.Block{
			"s3": schema.ListNestedBlock{
				Description: "S3-specific settings for configuring the backup storage location.",
				Validators:  atMostOne(),
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"s3_url": schema.StringAttribute{
							Optional:    true,
							Description: "The S3 URL endpoint.",
						},
						"s3_force_path_style": schema.BoolAttribute{
							Optional:    true,
							Description: "A boolean flag indicating whether to enforce the path-style URL for accessing S3.",
						},
						"credential_type": schema.StringAttribute{
							Required:    true,
							Validators:  []validator.String{stringvalidator.OneOf("secret", "sts")},
							Description: "The type of credentials used to access the S3 storage. Supported values are 'secret' for static credentials and 'sts' for temporary, token-based credentials.",
						},
						"access_key": schema.StringAttribute{
							Optional:    true,
							Sensitive:   true,
							Description: "The access key for S3 authentication (credential), required if 'credential_type' is set to 'secret'.",
						},
						"secret_key": schema.StringAttribute{
							Optional:    true,
							Sensitive:   true,
							Description: "The secret key for S3 authentication, required if 'credential_type' is set to 'secret'.",
						},
						"arn": schema.StringAttribute{
							Optional:    true,
							Description: "The Amazon Resource Name (ARN) of the IAM role to assume for accessing S3 when using 'sts' credentials.",
						},
						"external_id": schema.StringAttribute{
							Optional:    true,
							Description: "An external ID used for cross-account access to the S3 storage when using 'sts' credentials. Must be the tenant's own STS external ID, which Palette shows when you add an AWS account with STS credentials. Palette rejects any other value.",
						},
					},
				},
			},
			"gcp_storage_config": schema.ListNestedBlock{
				Description: "GCP storage settings for configuring the backup storage location.",
				Validators:  atMostOne(),
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"project_id": schema.StringAttribute{
							Required:    true,
							Description: "The GCP project ID.",
						},
						"gcp_json_credentials": schema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The GCP credentials in JSON format. These credentials are required to authenticate and manage.",
						},
					},
				},
			},
			"azure_storage_config": schema.ListNestedBlock{
				Description: "Azure storage settings for configuring the backup storage location.",
				Validators:  atMostOne(),
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"container_name": schema.StringAttribute{
							Required:    true,
							Description: "The container name.",
						},
						"storage_name": schema.StringAttribute{
							Required:    true,
							Description: "The storage name.",
						},
						"stock_keeping_unit": schema.StringAttribute{
							Required:    true,
							Description: "The stop-keeping unit. eg: `Standard_LRS`",
						},
						"resource_group": schema.StringAttribute{
							Required:    true,
							Description: "The resource group name.",
						},
						"azure_tenant_id": schema.StringAttribute{
							Required:    true,
							Description: "Unique tenant Id from Azure console.",
						},
						"azure_client_id": schema.StringAttribute{
							Required:    true,
							Description: "Unique client Id from Azure console.",
						},
						"subscription_id": schema.StringAttribute{
							Required:    true,
							Description: "Unique subscription Id from Azure console.",
						},
						"azure_client_secret": schema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "Azure secret for authentication.",
						},
					},
				},
			},
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *backupStorageLocationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.configure(req, resp)
}

// bslContext is the context of the resource; the default is `project`.
func (m bslModel) bslContext() string {
	if v := m.Context.ValueString(); v != "" {
		return v
	}
	return "project"
}

// definitelyEmpty and definitelyPresent report on a string that may not be known yet: an
// unknown value is neither, so the validations skip it.
func definitelyEmpty(v types.String) bool   { return !v.IsUnknown() && v.ValueString() == "" }
func definitelyPresent(v types.String) bool { return !v.IsUnknown() && v.ValueString() != "" }

func blockLen(l types.List) int { return len(l.Elements()) }

// ModifyPlan ports the CustomizeDiff of the SDK v2 resource: each provider needs its own
// settings and rejects the settings of the others.
func (r *backupStorageLocationResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	var plan bslModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := validateBackupStorageLocation(plan); err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
	}
}

func validateBackupStorageLocation(m bslModel) error {
	if m.StorageProvider.IsUnknown() || m.S3.IsUnknown() || m.GCP.IsUnknown() || m.Azure.IsUnknown() {
		return nil
	}
	provider := m.StorageProvider.ValueString()
	s3, gcp, azure := blockLen(m.S3), blockLen(m.GCP), blockLen(m.Azure)
	isS3 := provider == StorageProviderAWS || provider == StorageProviderMinio

	if isS3 && (s3 == 0 || definitelyEmpty(m.BucketName) || definitelyEmpty(m.Region)) {
		return fmt.Errorf("`s3, bucket_name & region` is required when location provider set to 'aws' or 'minio'")
	}
	if isS3 && (azure != 0 || gcp != 0) {
		return fmt.Errorf("`gcp_storage_config or azure_storage_config` are not allowed when location provider set to 'aws' or 'minio'")
	}
	if provider == StorageProviderGCP && (gcp == 0 || definitelyEmpty(m.BucketName)) {
		return fmt.Errorf("`gcp_storage_config & bucket_name` is required when location provider set to 'gcp'")
	}
	if provider == StorageProviderAzure && azure == 0 {
		return fmt.Errorf("`azure_storage_config` is required when location provider set to 'azure'")
	}
	if provider == StorageProviderAzure && (s3 != 0 || definitelyPresent(m.BucketName) || definitelyPresent(m.Region) || definitelyPresent(m.CACert)) {
		return fmt.Errorf("`s3, bucket_name, region & ca_cert` are not allowed when location provider set to 'azure'")
	}
	if provider == StorageProviderGCP && (azure != 0 || s3 != 0 || definitelyPresent(m.Region) || definitelyPresent(m.CACert)) {
		return fmt.Errorf("`azure_storage_config, s3, region, ca_cert` are not allowed when location provider set to 'gcp'")
	}
	return nil
}

func (r *backupStorageLocationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan bslModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Create(ctx, bslOperationTimeout)
	resp.Diagnostics.Append(diags...)

	uid, err := bslSave(ctx, r.client(plan.bslContext()), plan, "")
	if err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = types.StringValue(uid)
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals(ctx))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *backupStorageLocationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state bslModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := plan.Timeouts.Update(ctx, bslOperationTimeout)
	resp.Diagnostics.Append(diags...)

	// A failed update returns without saving, so Terraform keeps the prior state.
	if _, err := bslSave(ctx, r.client(plan.bslContext()), plan, state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(saveExplicitEmpty(ctx, resp.Private, plan.refreshedOptionals(ctx))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// bslSave validates the location and creates it, or updates it when uid is set. It returns the UID.
func bslSave(ctx context.Context, c *client.V1Client, plan bslModel, uid string) (string, error) {
	switch plan.StorageProvider.ValueString() {
	case StorageProviderMinio:
		s3, _, err := toBSLS3(ctx, plan)
		if err != nil {
			return "", err
		}
		// No credential validation required for minio
		if uid == "" {
			return c.CreateMinioBackupStorageLocation(s3)
		}
		return uid, c.UpdateMinioBackupStorageLocation(uid, s3)
	case StorageProviderGCP:
		gcp, cred, err := toBSLGCP(ctx, plan)
		if err != nil {
			return "", err
		}
		if err := c.ValidateGcpBackupStorageLocation(cred); err != nil {
			return "", err
		}
		if uid == "" {
			return c.CreateGcpBackupStorageLocation(gcp)
		}
		return uid, c.UpdateGcpBackupStorageLocation(uid, gcp)
	case StorageProviderAzure:
		azure, cred, err := toBSLAzure(ctx, plan)
		if err != nil {
			return "", err
		}
		if err := c.ValidateAzureBackupStorageLocation(cred); err != nil {
			return "", err
		}
		if uid == "" {
			return c.CreateAzureBackupStorageLocation(azure)
		}
		return uid, c.UpdateAzureBackupStorageLocation(uid, azure)
	default:
		s3, cred, err := toBSLS3(ctx, plan)
		if err != nil {
			return "", err
		}
		if err := c.ValidateS3BackupStorageLocation(cred); err != nil {
			return "", err
		}
		if uid == "" {
			return c.CreateS3BackupStorageLocation(s3)
		}
		return uid, c.UpdateS3BackupStorageLocation(uid, s3)
	}
}

func (r *backupStorageLocationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state bslModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	c := r.client(state.bslContext())
	uid := state.ID.ValueString()

	bsl, err := c.GetBackupStorageLocation(uid)
	if err != nil {
		resourceReadFailed(ctx, resp, err)
		return
	}
	if bsl == nil || bsl.Metadata == nil || bsl.Spec == nil {
		// Deleted - Terraform will recreate it
		resp.State.RemoveResource(ctx)
		return
	}
	state.Name = types.StringValue(bsl.Metadata.Name)
	state.IsDefault = types.BoolValue(bsl.Spec.IsDefault)
	storage := ""
	if bsl.Spec.Storage != nil {
		storage = string(*bsl.Spec.Storage)
	}
	explicit := loadExplicitEmpty(ctx, req.Private)

	remove := false
	switch state.StorageProvider.ValueString() {
	case StorageProviderMinio:
		if storage == string(models.V1LocationTypeMinio) {
			cfg, err := c.GetMinioBackupStorageLocation(uid)
			if err != nil {
				addAPIError(&resp.Diagnostics, err)
				return
			}
			if cfg == nil {
				remove = true
				break
			}
			resp.Diagnostics.Append(flattenBSLS3(ctx, &state, cfg, false, explicit)...)
		}
	case StorageProviderGCP:
		if storage == string(models.V1LocationTypeGcp) {
			cfg, err := c.GetGCPBackupStorageLocation(uid)
			if err != nil {
				addAPIError(&resp.Diagnostics, err)
				return
			}
			if cfg == nil {
				remove = true
				break
			}
			resp.Diagnostics.Append(flattenBSLGCP(ctx, &state, cfg, explicit)...)
		}
	case StorageProviderAzure:
		cfg, err := c.GetAzureBackupStorageLocation(uid)
		if err != nil {
			addAPIError(&resp.Diagnostics, err)
			return
		}
		if cfg == nil {
			remove = true
			break
		}
		resp.Diagnostics.Append(flattenBSLAzure(ctx, &state, cfg)...)
	default:
		if storage == string(models.V1LocationTypeS3) {
			cfg, err := c.GetS3BackupStorageLocation(uid)
			if err != nil {
				addAPIError(&resp.Diagnostics, err)
				return
			}
			if cfg == nil {
				remove = true
				break
			}
			resp.Diagnostics.Append(flattenBSLS3(ctx, &state, cfg, true, explicit)...)
		}
	}
	if remove {
		resp.State.RemoveResource(ctx)
		return
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *backupStorageLocationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state bslModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	_, diags := state.Timeouts.Delete(ctx, bslOperationTimeout)
	resp.Diagnostics.Append(diags...)

	if err := r.client(state.bslContext()).DeleteS3BackupStorageLocation(state.ID.ValueString()); err != nil {
		addAPIError(&resp.Diagnostics, err)
	}
}

// ImportState accepts `id_or_name` or `id_or_name:context`, the context being `project` (the
// default) or `tenant`.
func (r *backupStorageLocationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.providerConfigured(&resp.Diagnostics) {
		return
	}
	resourceContext, idOrName, err := parseBackupStorageLocationImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	c := r.client(resourceContext)

	// Try by UID first, then by name.
	bsl, err := c.GetBackupStorageLocation(idOrName)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("unable to retrieve backup storage location: %s", err), "")
		return
	}
	if bsl == nil {
		bsls, err := c.ListBackupStorageLocation()
		if err != nil {
			resp.Diagnostics.AddError(fmt.Sprintf("failed to list backup storage locations: %s", err), "")
			return
		}
		for _, candidate := range bsls {
			if candidate.Metadata != nil && candidate.Metadata.Name == idOrName {
				bsl = candidate
				break
			}
		}
	}
	if bsl == nil || bsl.Metadata == nil || bsl.Spec == nil {
		resp.Diagnostics.AddError(fmt.Sprintf("backup storage location with name '%s' not found in context %s", idOrName, resourceContext), "")
		return
	}

	storageProvider := mapAPITypeToTerraformProvider("")
	if bsl.Spec.Storage != nil {
		storageProvider = mapAPITypeToTerraformProvider(string(*bsl.Spec.Storage))
	}
	// Terraform reads the location after this, to fill in the rest of the state.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), bsl.Metadata.UID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), bsl.Metadata.Name)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("context"), resourceContext)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("storage_provider"), storageProvider)...)
}

// parseBackupStorageLocationImportID returns (context, idOrName). Supports:
// - id_or_name (defaults to project context)
// - id_or_name:context
func parseBackupStorageLocationImportID(importID string) (string, string, error) {
	if importID == "" {
		return "", "", fmt.Errorf("backup storage location import ID is required")
	}
	parts := strings.Split(importID, ":")
	if len(parts) == 2 {
		if parts[1] != "project" && parts[1] != "tenant" {
			return "", "", fmt.Errorf("invalid context '%s'. Expected 'project' or 'tenant'", parts[1])
		}
		return parts[1], parts[0], nil
	}
	if len(parts) == 1 {
		return "project", parts[0], nil
	}
	return "", "", fmt.Errorf("invalid import ID format. Expected 'id_or_name' or 'id_or_name:context', got: %s", importID)
}

// mapAPITypeToTerraformProvider maps API storage type values to Terraform provider constants
func mapAPITypeToTerraformProvider(apiType string) string {
	switch apiType {
	case "s3":
		return "aws" // API uses "s3" but Terraform uses "aws"
	case "gcp":
		return "gcp" // Same in both
	case "minio":
		return "minio" // Same in both
	case "azure":
		return "azure" // Same in both
	default:
		// Default to aws if unknown type
		return "aws"
	}
}

// refreshedOptionals are the optional attributes that Read refreshes from Palette.
func (m bslModel) refreshedOptionals(ctx context.Context) map[string]attr.Value {
	out := map[string]attr.Value{"region": m.Region, "bucket_name": m.BucketName}
	if s3, ok, _ := firstElement[bslS3Model](ctx, m.S3); ok {
		out["s3.s3_url"] = s3.S3URL
		out["s3.s3_force_path_style"] = s3.S3ForcePathStyle
		out["s3.access_key"] = s3.AccessKey
		out["s3.secret_key"] = s3.SecretKey
		out["s3.arn"] = s3.ARN
		out["s3.external_id"] = s3.ExternalID
	}
	return out
}

// flattenBSLS3 refreshes the S3 settings of an aws or minio location. Minio only knows static credentials.
func flattenBSLS3(ctx context.Context, state *bslModel, loc *models.V1UserAssetsLocationS3, aws bool, explicit explicitEmpty) diag.Diagnostics {
	var diags diag.Diagnostics
	if loc.Spec == nil || loc.Spec.Config == nil {
		return diags
	}
	cfg := loc.Spec.Config
	if cfg.CaCert != "" {
		state.CACert = types.StringValue(cfg.CaCert)
	}
	state.Region = explicit.refreshString("region", state.Region, derefString(cfg.Region))
	state.BucketName = explicit.refreshString("bucket_name", state.BucketName, derefString(cfg.BucketName))

	prior, _, d := firstElement[bslS3Model](ctx, state.S3)
	diags.Append(d...)
	s3 := bslS3Model{
		S3URL:            explicit.refreshString("s3.s3_url", prior.S3URL, cfg.S3URL),
		S3ForcePathStyle: explicit.refreshBool("s3.s3_force_path_style", prior.S3ForcePathStyle, cfg.S3ForcePathStyle != nil && *cfg.S3ForcePathStyle),
		CredentialType:   prior.CredentialType,
		AccessKey:        types.StringNull(),
		SecretKey:        types.StringNull(),
		ARN:              types.StringNull(),
		ExternalID:       types.StringNull(),
	}
	cred := cfg.Credentials
	if cred != nil && cred.CredentialType != nil {
		s3.CredentialType = types.StringValue(string(*cred.CredentialType))
		switch {
		case *cred.CredentialType == models.V1AwsCloudAccountCredentialTypeSecret:
			s3.AccessKey = explicit.refreshString("s3.access_key", prior.AccessKey, cred.AccessKey)
			s3.SecretKey = explicit.refreshString("s3.secret_key", prior.SecretKey, s3SecretKeyForRead(prior.SecretKey, cred.SecretKey))
		case aws && cred.Sts != nil:
			s3.ARN = explicit.refreshString("s3.arn", prior.ARN, cred.Sts.Arn)
			s3.ExternalID = explicit.refreshString("s3.external_id", prior.ExternalID, cred.Sts.ExternalID)
		}
	}
	list, d := listOf(ctx, bslS3AttrTypes, []bslS3Model{s3})
	diags.Append(d...)
	state.S3 = list
	return diags
}

// s3SecretKeyForRead prefers the configured secret from state and falls back to the API value only when it is not a masked placeholder.
func s3SecretKeyForRead(prior types.String, apiSecret string) string {
	if v := prior.ValueString(); v != "" {
		return v
	}
	if apiSecret != "" && !strings.Contains(apiSecret, "*") {
		return apiSecret
	}
	return ""
}

func flattenBSLGCP(ctx context.Context, state *bslModel, loc *models.V1UserAssetsLocationGcp, explicit explicitEmpty) diag.Diagnostics {
	var diags diag.Diagnostics
	if loc.Spec == nil || loc.Spec.Config == nil {
		return diags
	}
	state.BucketName = explicit.refreshString("bucket_name", state.BucketName, derefString(loc.Spec.Config.BucketName))
	prior, hasPrior, d := firstElement[bslGCPModel](ctx, state.GCP)
	diags.Append(d...)
	gcp := bslGCPModel{
		ProjectID:          types.StringValue(loc.Spec.Config.ProjectID),
		GCPJSONCredentials: types.StringNull(),
	}
	// The API masks the credentials, so the ones in state are kept, or they would show as perpetual drift.
	if hasPrior {
		gcp.GCPJSONCredentials = prior.GCPJSONCredentials
	}
	list, d := listOf(ctx, bslGCPAttrTypes, []bslGCPModel{gcp})
	diags.Append(d...)
	state.GCP = list
	return diags
}

func flattenBSLAzure(ctx context.Context, state *bslModel, loc *models.V1UserAssetsLocationAzure) diag.Diagnostics {
	var diags diag.Diagnostics
	if loc.Spec == nil || loc.Spec.Config == nil {
		return diags
	}
	cfg := loc.Spec.Config
	prior, hasPrior, d := firstElement[bslAzureModel](ctx, state.Azure)
	diags.Append(d...)
	azure := bslAzureModel{
		ContainerName:     types.StringValue(derefString(cfg.ContainerName)),
		StorageName:       types.StringValue(derefString(cfg.StorageName)),
		StockKeepingUnit:  types.StringValue(cfg.Sku),
		ResourceGroup:     types.StringValue(derefString(cfg.ResourceGroup)),
		AzureClientSecret: types.StringNull(),
	}
	if cfg.Credentials != nil {
		azure.AzureTenantID = types.StringValue(cfg.Credentials.TenantID)
		azure.AzureClientID = types.StringValue(cfg.Credentials.ClientID)
		azure.SubscriptionID = types.StringValue(cfg.Credentials.SubscriptionID)
	} else {
		azure.AzureTenantID = types.StringValue("")
		azure.AzureClientID = types.StringValue("")
		azure.SubscriptionID = types.StringValue("")
	}
	// The API masks the secret, so the one in state is kept, or it would show as perpetual drift.
	if hasPrior {
		azure.AzureClientSecret = prior.AzureClientSecret
	}
	list, d := listOf(ctx, bslAzureAttrTypes, []bslAzureModel{azure})
	diags.Append(d...)
	state.Azure = list
	return diags
}

func toBSLS3(ctx context.Context, m bslModel) (*models.V1UserAssetsLocationS3, *models.V1AwsS3BucketCredentials, error) {
	s3, ok, diags := firstElement[bslS3Model](ctx, m.S3)
	if diags.HasError() || !ok {
		return nil, nil, fmt.Errorf("`s3` block is required")
	}
	bucketName := m.BucketName.ValueString()
	region := m.Region.ValueString()
	forcePathStyle := s3.S3ForcePathStyle.ValueBool()
	entity := &models.V1UserAssetsLocationS3{
		Metadata: &models.V1ObjectMetaInputEntity{
			Name: m.Name.ValueString(),
		},
		Spec: &models.V1UserAssetsLocationS3Spec{
			Config: &models.V1S3StorageConfig{
				BucketName:       &bucketName,
				CaCert:           m.CACert.ValueString(),
				Credentials:      toAwsAccountCredential(s3),
				Region:           &region,
				S3ForcePathStyle: &forcePathStyle,
				S3URL:            s3.S3URL.ValueString(),
				UseRestic:        nil,
			},
			IsDefault: m.IsDefault.ValueBool(),
		},
	}
	cred := &models.V1AwsS3BucketCredentials{
		Bucket:      entity.Spec.Config.BucketName,
		Credentials: entity.Spec.Config.Credentials,
		Folder:      entity.Spec.Config.S3URL,
		Region:      entity.Spec.Config.Region,
	}
	return entity, cred, nil
}

func toBSLGCP(ctx context.Context, m bslModel) (*models.V1UserAssetsLocationGcp, *models.V1GcpAccountNameValidateSpec, error) {
	gcp, ok, diags := firstElement[bslGCPModel](ctx, m.GCP)
	if diags.HasError() || !ok {
		return nil, nil, fmt.Errorf("`gcp_storage_config` block is required")
	}
	bucketName := m.BucketName.ValueString()
	account := &models.V1UserAssetsLocationGcp{
		Metadata: &models.V1ObjectMetaInputEntity{
			Annotations: nil,
			Labels:      nil,
			Name:        m.Name.ValueString(),
		},
		Spec: &models.V1UserAssetsLocationGcpSpec{
			Config: &models.V1GcpStorageConfig{
				BucketName: &bucketName,
				Credentials: &models.V1GcpAccountEntitySpec{
					JSONCredentials: gcp.GCPJSONCredentials.ValueString(),
				},
				ProjectID: gcp.ProjectID.ValueString(),
			},
			IsDefault: m.IsDefault.ValueBool(),
			Type:      StorageProviderGCP,
		},
	}
	cred := &models.V1GcpAccountNameValidateSpec{
		BucketName: account.Spec.Config.BucketName,
		Credentials: &models.V1GcpAccountValidateSpec{
			JSONCredentials: account.Spec.Config.Credentials.JSONCredentials,
		},
		ProjectID: account.Spec.Config.ProjectID,
	}
	return account, cred, nil
}

func toBSLAzure(ctx context.Context, m bslModel) (*models.V1UserAssetsLocationAzure, *models.V1AzureCloudAccount, error) {
	az, ok, diags := firstElement[bslAzureModel](ctx, m.Azure)
	if diags.HasError() || !ok {
		return nil, nil, fmt.Errorf("`azure_storage_config` block is required")
	}
	containerName := az.ContainerName.ValueString()
	storageName := az.StorageName.ValueString()
	resourceGroup := az.ResourceGroup.ValueString()
	account := &models.V1UserAssetsLocationAzure{
		Metadata: &models.V1ObjectMetaInputEntity{
			Name: m.Name.ValueString(),
		},
		Spec: &models.V1UserAssetsLocationAzureSpec{
			Config: &models.V1AzureStorageConfig{
				ContainerName: &containerName,
				Credentials: &models.V1AzureAccountEntitySpec{
					ClientCloud:    StringPtr("public"),
					ClientID:       az.AzureClientID.ValueString(),
					ClientSecret:   az.AzureClientSecret.ValueString(),
					SubscriptionID: az.SubscriptionID.ValueString(),
					TenantID:       az.AzureTenantID.ValueString(),
				},
				ResourceGroup: &resourceGroup,
				Sku:           az.StockKeepingUnit.ValueString(),
				StorageName:   &storageName,
			},
			IsDefault: m.IsDefault.ValueBool(),
			Type:      StorageProviderAzure,
		},
	}
	cred := &models.V1AzureCloudAccount{
		AzureEnvironment: StringPtr("AzurePublicCloud"),
		ClientID:         &account.Spec.Config.Credentials.ClientID,
		ClientSecret:     &account.Spec.Config.Credentials.ClientSecret,
		Settings:         nil,
		TenantID:         &account.Spec.Config.Credentials.TenantID,
	}
	return account, cred, nil
}

func toAwsAccountCredential(s3 bslS3Model) *models.V1AwsCloudAccount {
	account := &models.V1AwsCloudAccount{}
	switch s3.CredentialType.ValueString() {
	case "", "secret":
		account.CredentialType = models.V1AwsCloudAccountCredentialTypeSecret.Pointer()
		account.AccessKey = s3.AccessKey.ValueString()
		account.SecretKey = s3.SecretKey.ValueString()
	case "sts":
		account.CredentialType = models.V1AwsCloudAccountCredentialTypeSts.Pointer()
		account.Sts = &models.V1AwsStsCredentials{
			Arn:        s3.ARN.ValueString(),
			ExternalID: s3.ExternalID.ValueString(),
		}
	}
	return account
}
