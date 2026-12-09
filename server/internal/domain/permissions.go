package domain

// Permission codes for the fixed platform roles. Roles are not customizable;
// this table is the single source of truth for coarse-grained authorization.
const (
	PermDashboardRead            = "dashboard.read"
	PermFamilyRead               = "family.read"
	PermFamilyStatusWrite        = "family.status.write"
	PermFamilyExport             = "family.export"
	PermFamilyResetSuperPassword = "family.reset_super_password"
	PermFamilyPurge              = "family.purge"
	PermFeedbackRead             = "feedback.read"
	PermFeedbackWrite            = "feedback.write"
	PermRegistrationRead         = "registration.read"
	PermRegistrationWrite        = "registration.write"
	PermVaccineRead              = "vaccine.read"
	PermVaccineWrite             = "vaccine.write"
	PermInfraRead                = "infra.read"
	PermInfraWrite               = "infra.write"
	PermSettingsRead             = "settings.read"
	PermSettingsWrite            = "settings.write"
	PermAdminRead                = "admin.read"
	PermAdminWrite               = "admin.write"
	PermAdminResetPassword       = "admin.reset_password"
	PermAdminTransferSuper       = "admin.transfer_super"
	PermOpsApprove               = "ops.approve"
	PermAuditRead                = "audit.read"
	PermAuditExport              = "audit.export"
)

var rolePermissions = map[string]map[string]bool{
	AdminRolePlatformSuper: {
		PermDashboardRead: true, PermFamilyRead: true, PermFamilyStatusWrite: true,
		PermFamilyExport: true, PermFamilyResetSuperPassword: true, PermFamilyPurge: true,
		PermFeedbackRead: true, PermFeedbackWrite: true,
		PermRegistrationRead: true, PermRegistrationWrite: true,
		PermVaccineRead: true, PermVaccineWrite: true,
		PermInfraRead: true, PermInfraWrite: true,
		PermSettingsRead: true, PermSettingsWrite: true,
		PermAdminRead: true, PermAdminWrite: true,
		PermAdminResetPassword: true, PermAdminTransferSuper: true,
		PermOpsApprove: true, PermAuditRead: true, PermAuditExport: true,
	},
	AdminRoleOps: {
		PermDashboardRead: true, PermFamilyRead: true, PermFamilyStatusWrite: true,
		PermFamilyExport:     true,
		PermFeedbackRead:     true,
		PermRegistrationRead: true, PermRegistrationWrite: true,
		PermVaccineRead: true, PermVaccineWrite: true,
		PermInfraRead: true, PermInfraWrite: true,
		PermSettingsRead: true, PermSettingsWrite: true,
		PermAdminRead: true, PermOpsApprove: true,
		PermAuditRead: true, PermAuditExport: true,
	},
	AdminRoleSupport: {
		PermDashboardRead: true, PermFamilyRead: true, PermFamilyStatusWrite: true,
		PermFamilyExport: true, PermFamilyResetSuperPassword: true,
		PermFeedbackRead: true, PermFeedbackWrite: true,
		PermRegistrationRead: true,
		PermVaccineRead:      true,
		PermInfraRead:        true,
		PermSettingsRead:     true,
		PermAuditRead:        true,
	},
}

// HasPermission reports whether the fixed role grants the permission code.
func HasPermission(role, permission string) bool {
	perms, ok := rolePermissions[role]
	if !ok {
		return false
	}
	return perms[permission]
}
