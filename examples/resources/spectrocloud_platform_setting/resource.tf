resource "spectrocloud_platform_setting" "platform_settings" {
  context                        = "tenant"
  enable_auto_remediation        = true
  session_timeout                = 230
  cluster_auto_remediation       = false
  automatic_cluster_role_binding = false
  non_fips_addon_pack            = true
  non_fips_features              = true
  non_fips_cluster_import        = true
  pause_agent_upgrades           = "lock"
  # Optional: change this to the current time to re-apply the pause to all clusters in the tenant,
  # including clusters and projects that opted out.
  # pause_agent_upgrades_reapply_trigger = "2026-12-01T10:30:00Z"
  login_banner {
    title   = "test"
    message = "test"
  }
}

## import existing platform settings
#import {
#  to = spectrocloud_platform_setting.platform_setting
#  id = "{tenantUID/ProjectUID}:{tenant/project)}" // tenant-uid:tenant or project-uid:project
#}
