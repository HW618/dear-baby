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

// Care record categories (care_records.category).
const (
	CareCategoryFeeding    = "feeding"
	CareCategoryDiaper     = "diaper"
	CareCategorySleep      = "sleep"
	CareCategoryStatusNote = "status_note"
)

// Canonical OpenAPI ErrorResponse codes.
const (
	ErrCodeInvalidArgument       = "INVALID_ARGUMENT"
	ErrCodeUnauthorized          = "UNAUTHORIZED"
	ErrCodeForbidden             = "FORBIDDEN"
	ErrCodeNotFound              = "NOT_FOUND"
	ErrCodeGone                  = "GONE"
	ErrCodePreconditionFailed    = "PRECONDITION_FAILED"
	ErrCodeDuplicateWithin5Min   = "DUPLICATE_WITHIN_5_MINUTES"
	ErrCodeRecordIDConflict      = "RECORD_ID_CONFLICT"
	ErrCodeRateLimited           = "RATE_LIMITED"
	ErrCodeNotImplemented        = "NOT_IMPLEMENTED"
)

// DefaultTimeZone is the default calendar day timezone for aggregations.
const DefaultTimeZone = "Asia/Shanghai"
