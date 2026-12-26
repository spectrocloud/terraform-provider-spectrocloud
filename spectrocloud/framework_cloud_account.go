package spectrocloud

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/spectrocloud/palette-sdk-go/client"
)

// Shared by the spectrocloud_cloudaccount_* resources.

// OverlordUID is the annotation that holds the ID of the private cloud gateway of a cloud account.
const OverlordUID = "overlordUid"

// defaultAccountContext is the context used when none is configured.
const defaultAccountContext = "project"

// accountContextAttribute is the `context` attribute of a cloud account.
//
// SDK v2 declared it optional with a default of "project". A Framework attribute that
// has a default must also be computed, because Terraform rejects a plan that sets a
// value for a non-computed attribute the configuration leaves unset. So it is optional
// and computed here. No configuration or state changes for users; the schema reports
// the attribute as computed as well.
func accountContextAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Default:     stringdefault.StaticString(defaultAccountContext),
		Validators:  []validator.String{stringvalidator.OneOf("", "project", "tenant")},
		Description: description,
	}
}

// accountContext returns the context to use: the configured one, or the default.
func accountContext(v types.String) string {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return defaultAccountContext
	}
	return v.ValueString()
}

// parseAccountImportID splits an import ID of the form "id_or_name:scope", where the
// scope is `project` or `tenant`.
func parseAccountImportID(importID string) (scope, accountID string, err error) {
	parts := strings.Split(importID, ":")
	if len(parts) == 2 && (parts[1] == "tenant" || parts[1] == "project") {
		return parts[1], parts[0], nil
	}
	return "", "", fmt.Errorf("invalid cluster ID format specified for import %s", importID)
}

// importCloudAccount resolves the import ID of a cloud account, "id_or_name:scope", to
// the account's UID and name. The account is looked up by UID first, then by name, and
// its scope must match the one given.
func importCloudAccount(c *client.V1Client, accountType, importID string) (uid, name, scope string, err error) {
	scope, accountID, err := parseAccountImportID(importID)
	if err != nil {
		return "", "", "", err
	}

	account, err := c.GetCloudAccount(accountID)
	if err != nil && accountType != "" {
		resolved, resolveErr := resolveAccountByName(c, accountType, accountID, scope)
		if resolveErr != nil {
			return "", "", "", fmt.Errorf("unable to retrieve cloud account by id or name: %s", resolveErr)
		}
		accountID = resolved
		account, err = c.GetCloudAccount(accountID)
	}
	if err != nil {
		return "", "", "", fmt.Errorf("unable to retrieve cluster data: %s", err)
	}
	if account.Metadata.Annotations != nil && scope != account.Metadata.Annotations["scope"] {
		return "", "", "", fmt.Errorf("CloudAccount scope mismatch: %s != %s", scope, account.Metadata.Annotations["scope"])
	}
	return accountID, account.Metadata.Name, scope, nil
}

// importCloudAccountState runs importCloudAccount for the import ID "id_or_name:scope" and
// stores the result in the import state.
func importCloudAccountState(ctx context.Context, c *client.V1Client, accountType, importID string, resp *resource.ImportStateResponse) {
	uid, name, scope, err := importCloudAccount(c, accountType, importID)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), uid)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("context"), scope)...)
}
