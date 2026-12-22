// Package domain defines canonical entities, enums, error codes, and invariants
// matching docs/API-SPEC.md, api/openapi.yaml, and server/migrations/*.sql.
package domain

// Family member roles (members.role).
const (
	MemberRoleSuperAdmin = "super_admin"
	MemberRoleAdmin      = "admin"
	MemberRoleEditor     = "editor"
	MemberRoleViewer     = "viewer"
)

// Platform admin roles (admin_users.role).
const (
	AdminRolePlatformSuper = "platform_super"
	AdminRoleOps           = "ops"
	AdminRoleSupport       = "support"
)

// Family statuses (families.status).
const (
	FamilyStatusActive    = "active"
	FamilyStatusAttention = "attention"
	FamilyStatusDisabled  = "disabled"
)

// Admin user statuses (admin_users.status).
const (
	AdminStatusActive   = "active"
	AdminStatusDisabled = "disabled"
)

// Admin access token scopes. A scoped token only permits the endpoints needed
// to finish the forced step (password change or 2FA setup).
const (
	AdminScopeFull           = "full"
	AdminScopePasswordChange = "password_change"
	AdminScopeTwoFASetup     = "twofa_setup"
)

// Care record categories (care_records.category).
const (
	CareCategoryFeeding    = "feeding"
	CareCategoryDiaper     = "diaper"
	CareCategorySleep      = "sleep"
	CareCategoryStatusNote = "status_note"
)

// Care record sub-types (care_records.sub_type).
const (
	SubTypeFormula      = "formula"
	SubTypeBreastDirect = "breast_direct"
	SubTypeBottle       = "bottle"
	SubTypeFood         = "food"

	SubTypeDry  = "dry"
	SubTypePee  = "pee"
	SubTypePoop = "poop"
	SubTypeBoth = "both"

	SubTypeNap        = "nap"
	SubTypeNightSleep = "night_sleep"

	SubTypeTemp    = "temp"
	SubTypeMed     = "med"
	SubTypeSpitUp  = "spit_up"
	SubTypeMood    = "mood"
	SubTypeSkin    = "skin"
	SubTypeIllness = "illness"
	SubTypeOther   = "other"
)

// Care record statuses (care_records.status).
const (
	CareStatusCompleted  = "completed"
	CareStatusInProgress = "in_progress"
)

// Care record sources (care_records.source).
const (
	CareSourceManual  = "manual"
	CareSourceVoice11 = "voice_v11"
)

// Vaccine record statuses.
const (
	VaccineStatusPending   = "pending"
	VaccineStatusScheduled = "scheduled"
	VaccineStatusCompleted = "completed"
	VaccineStatusSkipped   = "skipped"
	VaccineDisplayOverdue  = "overdue"
)

// Storage object purposes and statuses.
const (
	StoragePurposeBabyAvatar         = "baby_avatar"
	StoragePurposeFeedbackScreenshot = "feedback_screenshot"
	StoragePurposeDiaperPhoto        = "diaper_photo"
	StoragePurposeDiaryPhoto         = "diary_photo"
	StoragePurposeBabyAlbum          = "baby_album"
	StoragePurposeHealthPhoto        = "health_photo"
	StoragePurposeHealthDocument     = "health_document"

	StorageStatusActive = "active"
)

// Ops request types and statuses.
const (
	OpsTypeServiceRestart = "service_restart"
	OpsTypeBackupDownload = "backup_download"
	OpsTypeFamilyExport   = "family_export"
	OpsTypeManualBackup   = "manual_backup"

	OpsStatusPending  = "pending"
	OpsStatusApproved = "approved"
	OpsStatusRejected = "rejected"
)

// Audit log modules & risk levels.
const (
	AuditModuleAccount = "account"
	AuditModuleFamily  = "family"
	AuditModuleInvite  = "invite"
	AuditModuleConfig  = "config"
	AuditModuleContent = "content"

	RiskLow    = "low"
	RiskMedium = "medium"
	RiskHigh   = "high"
)

// Platform settings keys (matching 000002_seed_defaults.up.sql).
const (
	SettingRegistrationOpen          = "registration.open"
	SettingRegistrationClosedTip     = "registration.closed_tip"
	SettingRegistrationKeepInvites   = "registration.keep_issued_invites"
	SettingRegistrationKeepJoinEntry = "registration.keep_join_entry"
	SettingRegistrationEmailVerify   = "registration.email_verify_enabled"
	SettingRegistrationSMSVerify     = "registration.sms_verify_enabled"
	SettingRegistrationRateLimit     = "registration.rate_limit"
	SettingMessagingSMTP             = "messaging.smtp_config"
	SettingMessagingSMS              = "messaging.sms_config"
	SettingDisabledFamilyRetention   = "audit.disabled_family_retention_days"
	SettingAdminNotificationPrefs    = "admin.notification_prefs"
	SettingVoiceEnabled              = "voice.enabled"
	SettingVoiceDailyQuota           = "voice.daily_quota_per_family"
	SettingSiteAdminPath             = "site.admin_path"
	SettingSiteBrandTitle            = "site.brand_title"
	SettingSiteHeroSubtitle          = "site.hero_subtitle"
	SettingSiteIOSDownloadURL        = "site.ios_download_url"
	SettingSiteAndroidDownloadURL    = "site.android_download_url"
	SettingSiteAppVersion            = "site.app_version"
	SettingSiteReleaseNotes          = "site.release_notes"
	SettingSiteWeChatMiniappTip      = "site.wechat_miniapp_tip"
	SettingSiteICPRecord             = "site.icp_record"
	SettingSitePoliceRecord          = "site.police_record"
	SettingSiteContactEmail          = "site.contact_email"
)

// Canonical OpenAPI ErrorResponse codes.
const (
	ErrCodeInvalidArgument     = "INVALID_ARGUMENT"
	ErrCodeValidation          = "VALIDATION_ERROR"
	ErrCodeUnauthorized        = "UNAUTHORIZED"
	ErrCodeForbidden           = "FORBIDDEN"
	ErrCodeNotFound            = "NOT_FOUND"
	ErrCodeGone                = "GONE"
	ErrCodeConflict            = "CONFLICT"
	ErrCodePreconditionFailed  = "PRECONDITION_FAILED"
	ErrCodeDuplicateWithin5Min = "DUPLICATE_WITHIN_5_MINUTES"
	ErrCodeRecordIDConflict    = "RECORD_ID_CONFLICT"
	ErrCodeActiveSleepExists   = "ACTIVE_SLEEP_EXISTS"
	ErrCodeEmailAlreadyExists  = "EMAIL_ALREADY_EXISTS"
	ErrCodeFamilyCodeConflict  = "FAMILY_CODE_CONFLICT"
	ErrCodeRegistrationClosed  = "REGISTRATION_CLOSED"
	ErrCodeCaptchaRequired     = "CAPTCHA_REQUIRED"
	ErrCodeTwoFARequired       = "TWOFA_REQUIRED"
	ErrCodeTwoFASetupRequired  = "TWO_FA_SETUP_REQUIRED"
	ErrCodeMustChangePassword  = "MUST_CHANGE_PASSWORD"
	ErrCodeSuperAdminExists    = "SUPER_ADMIN_EXISTS"
	ErrCodeLastSuperProtected  = "LAST_SUPER_ADMIN_PROTECTED"
	ErrCodeAdminHasHistory     = "ADMIN_HAS_BUSINESS_HISTORY"
	ErrCodeFamilyPurgeConfirm  = "FAMILY_PURGE_CONFIRMATION_REQUIRED"
	ErrCodeTagLimitReached     = "TAG_LIMIT_REACHED"
	ErrCodeRateLimited         = "RATE_LIMITED"
	ErrCodeQuotaExceeded       = "QUOTA_EXCEEDED"
	ErrCodeHealthArchiveLimit  = "HEALTH_ARCHIVE_LIMIT_REACHED"
	ErrCodeFileTooLarge        = "FILE_TOO_LARGE"
	ErrCodeWeChatNotBound      = "WECHAT_NOT_BOUND"
	ErrCodeNotImplemented      = "NOT_IMPLEMENTED"
	ErrCodeInternal            = "INTERNAL_ERROR"

	// V1.3 setup, backend and media contract error codes (API-SPEC §10.9).
	ErrCodeSetupRequired                  = "SETUP_REQUIRED"
	ErrCodeSetupTokenInvalid              = "SETUP_TOKEN_INVALID"
	ErrCodeSetupTokenExpired              = "SETUP_TOKEN_EXPIRED"
	ErrCodeSetupAlreadyCompleted          = "SETUP_ALREADY_COMPLETED"
	ErrCodeSetupEnvOverride               = "SETUP_ENV_OVERRIDE"
	ErrCodeBackendTestFailed              = "BACKEND_TEST_FAILED"
	ErrCodeBackendSwitchRequiresMigration = "BACKEND_SWITCH_REQUIRES_MIGRATION"
	ErrCodeBackupInProgress               = "BACKUP_IN_PROGRESS"

	// V1.5 backup destination, key, media-sync and export error codes
	// (2026-12-21 V1.5 design §4 / §9.2).
	ErrCodeBackupKeyNotConfigured    = "BACKUP_KEY_NOT_CONFIGURED"
	ErrCodeBackupKeyMismatch         = "BACKUP_KEY_MISMATCH"
	ErrCodeBackupDestinationNotReady = "BACKUP_DESTINATION_NOT_READY"
	ErrCodeBackupPathInvalid         = "BACKUP_PATH_INVALID"
	ErrCodeBackupPathOverlap         = "BACKUP_PATH_OVERLAP"
	ErrCodeWebDAVPasswordRequired    = "WEBDAV_PASSWORD_REQUIRED"
	ErrCodeMediaSyncS3Unavailable    = "MEDIA_SYNC_UNAVAILABLE_S3"
	ErrCodeMediaSyncInProgress       = "MEDIA_SYNC_IN_PROGRESS"
	ErrCodeExportInProgress          = "EXPORT_IN_PROGRESS"
	ErrCodeExportDiskInsufficient    = "EXPORT_DISK_INSUFFICIENT"
	ErrCodeBackupDecryptionFailed    = "BACKUP_DECRYPTION_FAILED"
	ErrCodeUploadOffsetMismatch      = "UPLOAD_OFFSET_MISMATCH"
	ErrCodeUploadHashMismatch        = "UPLOAD_HASH_MISMATCH"
	ErrCodeUploadSessionExpired      = "UPLOAD_SESSION_EXPIRED"
	ErrCodeUploadSessionNotFound     = "UPLOAD_SESSION_NOT_FOUND"
	ErrCodeMediaSignatureInvalid     = "MEDIA_SIGNATURE_INVALID"
	ErrCodeMediaThumbnailNotReady    = "MEDIA_THUMBNAIL_NOT_READY"

	ThumbStatusNone           = "none"
	ThumbStatusPending        = "pending"
	ThumbStatusReady          = "ready"
	ThumbStatusFailed         = "failed"
	ThumbStatusUnavailable    = "unavailable"
	ErrCodeGeoNotAvailable    = "GEO_NOT_AVAILABLE"
	ErrCodeBackendUnavailable = "BACKEND_UNAVAILABLE"
	ErrCodeServerIDMismatch   = "SERVER_ID_MISMATCH"
)

// DefaultTimeZone is the default calendar day timezone for aggregations.
const DefaultTimeZone = "Asia/Shanghai"

// MaxCustomTagsPerFamily and MaxTagsPerRecord match DB constraints.
const (
	MaxCustomTagsPerFamily = 20
	MaxTagsPerRecord       = 3
	MaxAlbumTags           = 5
	MaxBabiesPerFamily     = 10
	MaxMediaObjectBytes    = 50 * 1024 * 1024
	MaxCarePhotoBytes      = 1 * 1024 * 1024
	MaxVoiceAudioBytes     = 10 * 1024 * 1024
	MaxImportCSVBytes      = 2 * 1024 * 1024
	MaxImportCSVRows       = 200
)

// PresetUsernames returns the 7 preset family role nicknames.
func PresetUsernames() []string {
	return []string{"爸爸", "妈妈", "爷爷", "奶奶", "姥姥", "姥爷", "月嫂"}
}

// PresetTags returns the 7 preset care record tags (also enforced in 000003 migration).
func PresetTags() []string {
	return []string{"随手记", "吐奶", "体温", "吃药", "情绪", "皮肤", "其他"}
}

// IsPresetTag reports whether name matches one of the 7 preset tags.
func IsPresetTag(name string) bool {
	for _, p := range PresetTags() {
		if p == name {
			return true
		}
	}
	return false
}

// MemberTonePool lists the allowed member badge tones.
func MemberTonePool() []string {
	return []string{"coral", "blue", "sage", "amber", "muted"}
}

// FixedSkinStatuses lists the 4 fixed skin status options.
func IsFixedSkinStatus(s string) bool {
	switch s {
	case "正常", "红疹", "干燥", "红屁屁":
		return true
	default:
		return false
	}
}

// IsAbnormalStoolColor reports whether stool_color triggers medical alert.
func IsAbnormalStoolColor(color string) bool {
	switch color {
	case "gray_white", "red_blood", "black":
		return true
	default:
		return false
	}
}

// ValidCategorySubType checks that category and sub_type match DB constraint chk_care_records_category_subtype.
func ValidCategorySubType(category, subType string) bool {
	switch category {
	case CareCategoryFeeding:
		return subType == SubTypeFormula || subType == SubTypeBreastDirect || subType == SubTypeBottle || subType == SubTypeFood
	case CareCategoryDiaper:
		return subType == SubTypeDry || subType == SubTypePee || subType == SubTypePoop || subType == SubTypeBoth
	case CareCategorySleep:
		return subType == SubTypeNap || subType == SubTypeNightSleep
	case CareCategoryStatusNote:
		return subType == SubTypeTemp || subType == SubTypeMed || subType == SubTypeSpitUp || subType == SubTypeMood || subType == SubTypeSkin || subType == SubTypeIllness || subType == SubTypeOther
	default:
		return false
	}
}

// IsAllowedImageMIME checks supported image content types for uploads.
func IsAllowedImageMIME(ct string) bool {
	switch ct {
	case "image/jpeg", "image/png", "image/webp":
		return true
	default:
		return false
	}
}

// IsAllowedAlbumVideoMIME checks supported video content types for M3 baby album.
func IsAllowedAlbumVideoMIME(ct string) bool {
	switch ct {
	case "video/mp4", "video/quicktime":
		return true
	default:
		return false
	}
}
