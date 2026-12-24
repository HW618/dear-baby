package domain

import "time"

// MessageResponse matches components.schemas.MessageResponse.
type MessageResponse struct {
	Message string `json:"message"`
}

// PublicRegistrationPolicy matches components.schemas.PublicRegistrationPolicy.
type PublicRegistrationPolicy struct {
	OpenRegistration   bool   `json:"open_registration"`
	ClosedTip          string `json:"closed_tip"`
	KeepIssuedInvites  bool   `json:"keep_issued_invites"`
	KeepJoinEntry      bool   `json:"keep_join_entry"`
	EmailVerifyEnabled bool   `json:"email_verify_enabled"`
	SMSVerifyEnabled   bool   `json:"sms_verify_enabled"`
}

// PublicInvitePreview matches components.schemas.PublicInvitePreview.
type PublicInvitePreview struct {
	FamilyName     string    `json:"family_name"`
	InviterLabel   string    `json:"inviter_label"`
	MemberUsername *string   `json:"member_username,omitempty"`
	MemberRole     *string   `json:"member_role,omitempty"`
	BabyNickname   string    `json:"baby_nickname"`
	BabyAgeLabel   string    `json:"baby_age_label"`
	ExpiresAt      time.Time `json:"expires_at"`
}

// PublicPasswordResetInfo matches components.schemas.PublicPasswordResetInfo.
type PublicPasswordResetInfo struct {
	FamilyName     string    `json:"family_name"`
	MemberUsername string    `json:"member_username"`
	ExpiresAt      time.Time `json:"expires_at"`
	RemainingViews int       `json:"remaining_views"`
}

// RegisterBabyInput represents baby initialization inside RegisterFamilyRequest.
type RegisterBabyInput struct {
	Nickname         string  `json:"nickname"`
	FullName         *string `json:"full_name,omitempty"`
	Gender           string  `json:"gender,omitempty"`
	Birthday         string  `json:"birthday"`
	ExpectedBirthday *string `json:"expected_birthday,omitempty"`
	Allergies        *string `json:"allergies,omitempty"`
}

// FamilyCodeCheckResponse matches components.schemas.FamilyCodeCheckResponse.
type FamilyCodeCheckResponse struct {
	Available      bool     `json:"available"`
	NormalizedCode string   `json:"normalized_code"`
	Reason         *string  `json:"reason,omitempty"`
	Message        string   `json:"message,omitempty"`
	Suggestions    []string `json:"suggestions"`
}

// RegisterFamilyRequest matches components.schemas.RegisterFamilyRequest.
type RegisterFamilyRequest struct {
	Email                  string            `json:"email"`
	Password               string            `json:"password"`
	EmailCode              *string           `json:"email_code,omitempty"`
	Phone                  *string           `json:"phone,omitempty"`
	SMSCode                *string           `json:"sms_code,omitempty"`
	RegistrationInviteCode *string           `json:"registration_invite_code,omitempty"`
	FamilyCode             string            `json:"family_code"`
	FamilyName             string            `json:"family_name"`
	AdminUsername          string            `json:"admin_username"`
	PrivacyConsent         bool              `json:"privacy_consent"`
	DeviceName             string            `json:"device_name,omitempty"`
	Platform               string            `json:"platform,omitempty"`
	Baby                   RegisterBabyInput `json:"baby"`
}

// AuthTokens matches components.schemas.AuthTokens.
type AuthTokens struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	ExpiresInSeconds int64  `json:"expires_in_seconds"`
}

// FamilySummary matches components.schemas.FamilySummary.
type FamilySummary struct {
	ID              string     `json:"id"`
	FamilyCode      string     `json:"family_code"`
	Name            string     `json:"name"`
	Status          string     `json:"status"`
	AllowMutualEdit bool       `json:"allow_mutual_edit"`
	CreatedAt       *time.Time `json:"created_at,omitempty"`
}

// MemberSummary matches components.schemas.MemberSummary.
type MemberSummary struct {
	ID           string     `json:"id"`
	Username     string     `json:"username"`
	Role         string     `json:"role"`
	IsActive     bool       `json:"is_active"`
	StatusLabel  string     `json:"status_label"`
	Tone         string     `json:"tone"`
	LastActiveAt *time.Time `json:"last_active_at"`
	Version      int64      `json:"version"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// BabyProfile matches components.schemas.BabyProfile.
type BabyProfile struct {
	ID                    string    `json:"id"`
	FamilyID              string    `json:"family_id"`
	Nickname              string    `json:"nickname"`
	FullName              *string   `json:"full_name"`
	AvatarURL             *string   `json:"avatar_url"`
	AvatarBucket          string    `json:"-"`
	AvatarObjectKey       string    `json:"-"`
	AvatarStorageObjectID string    `json:"-"`
	Gender                string    `json:"gender"`
	Birthday              string    `json:"birthday"`
	ExpectedBirthday      *string   `json:"expected_birthday"`
	AgeMonths             int       `json:"age_months"`
	AgeLabel              string    `json:"age_label"`
	BloodType             *string   `json:"blood_type"`
	Allergies             *string   `json:"allergies"`
	BirthWeightKg         *float64  `json:"birth_weight_kg"`
	BirthLengthCm         *float64  `json:"birth_length_cm"`
	FeedingMode           *string   `json:"feeding_mode"`
	Note                  *string   `json:"note"`
	IsDefault             bool      `json:"is_default"`
	IsArchived            bool      `json:"is_archived"`
	DisplayOrder          int       `json:"display_order"`
	Version               int64     `json:"version"`
	UpdatedAt             time.Time `json:"updated_at"`
}

// UpdateBabyRequest matches components.schemas.UpdateBabyRequest.
type UpdateBabyRequest struct {
	Nickname              *string  `json:"nickname"`
	FullName              *string  `json:"full_name"`
	Gender                *string  `json:"gender"`
	Birthday              *string  `json:"birthday"`
	ExpectedBirthday      *string  `json:"expected_birthday"`
	BloodType             *string  `json:"blood_type"`
	Allergies             *string  `json:"allergies"`
	BirthWeightKg         *float64 `json:"birth_weight_kg"`
	BirthLengthCm         *float64 `json:"birth_length_cm"`
	FeedingMode           *string  `json:"feeding_mode"`
	Note                  *string  `json:"note"`
	ClearBirthWeight      bool     `json:"-"`
	ClearBirthLength      bool     `json:"-"`
	ClearFullName         bool     `json:"-"`
	ClearExpectedBirthday bool     `json:"-"`
	ClearBloodType        bool     `json:"-"`
	ClearAllergies        bool     `json:"-"`
	ClearFeedingMode      bool     `json:"-"`
	ClearNote             bool     `json:"-"`
}

// AuthSessionResponse matches components.schemas.AuthSessionResponse.
type AuthSessionResponse struct {
	Tokens             AuthTokens    `json:"tokens"`
	Member             MemberSummary `json:"member"`
	Family             FamilySummary `json:"family"`
	Babies             []BabyProfile `json:"babies"`
	MustChangePassword bool          `json:"must_change_password"`
}

// FamilyDetail matches components.schemas.FamilyDetail.
type FamilyDetail struct {
	Family        FamilySummary `json:"family"`
	CurrentMember MemberSummary `json:"current_member"`
	Babies        []BabyProfile `json:"babies"`
	MembersCount  int           `json:"members_count"`
}

// MemberInviteResult matches components.schemas.MemberInviteResult.
type MemberInviteResult struct {
	InviteURL  string    `json:"invite_url"`
	InviteCode string    `json:"invite_code"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// CustomTag matches components.schemas.CustomTag.
type CustomTag struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

// CareRecord matches components.schemas.CareRecord.
type CareRecord struct {
	ID                  string            `json:"id"`
	BabyID              string            `json:"baby_id"`
	CreatorID           string            `json:"creator_id"`
	CreatorName         string            `json:"creator_name"`
	CreatorIsActive     bool              `json:"creator_is_active"`
	EndedByID           *string           `json:"ended_by_id"`
	EndedByName         *string           `json:"ended_by_name"`
	UpdatedByID         *string           `json:"updated_by_id"`
	Category            string            `json:"category"`
	SubType             string            `json:"sub_type"`
	StartTime           time.Time         `json:"start_time"`
	EndTime             *time.Time        `json:"end_time"`
	Status              string            `json:"status"`
	DetailPayload       map[string]any    `json:"detail_payload"`
	DetailSchemaVersion int               `json:"detail_schema_version"`
	Note                *string           `json:"note"`
	Tags                []string          `json:"tags"`
	IsBackfill          bool              `json:"is_backfill"`
	Source              string            `json:"source"`
	Photos              []MediaAttachment `json:"photos"`
	IsDeleted           bool              `json:"is_deleted"`
	Version             int64             `json:"version"`
	UpdatedAt           time.Time         `json:"updated_at"`
}

// CreateCareRecordRequest matches components.schemas.CreateCareRecordRequest.
type CreateCareRecordRequest struct {
	ID                  string         `json:"id"`
	Category            string         `json:"category"`
	SubType             string         `json:"sub_type"`
	StartTime           time.Time      `json:"start_time"`
	EndTime             *time.Time     `json:"end_time"`
	DetailPayload       map[string]any `json:"detail_payload"`
	DetailSchemaVersion *int           `json:"detail_schema_version"`
	Note                *string        `json:"note"`
	Tags                []string       `json:"tags"`
	IsBackfill          bool           `json:"is_backfill"`
	Force               bool           `json:"force"`
	PhotoObjectIDs      []string       `json:"photo_object_ids,omitempty"`
}

// UpdateCareRecordRequest matches components.schemas.UpdateCareRecordRequest.
type UpdateCareRecordRequest struct {
	SubType             *string        `json:"sub_type"`
	StartTime           *time.Time     `json:"start_time"`
	EndTime             *time.Time     `json:"end_time"`
	DetailPayload       map[string]any `json:"detail_payload"`
	DetailSchemaVersion *int           `json:"detail_schema_version"`
	Note                *string        `json:"note"`
	Tags                *[]string      `json:"tags"`
	PhotoObjectIDs      *[]string      `json:"photo_object_ids"`
}

// DayCareStats matches components.schemas.DayCareStats.
type DayCareStats struct {
	Date              string `json:"date"`
	TotalMilkMl       int    `json:"total_milk_ml"`
	PeeCount          int    `json:"pee_count"`
	PoopCount         int    `json:"poop_count"`
	TotalSleepMinutes int    `json:"total_sleep_minutes"`
	RecordCount       int    `json:"record_count"`
}

// HomeReminder matches components.schemas.HomeReminder.
type HomeReminder struct {
	Kind     string  `json:"kind"`
	Title    string  `json:"title"`
	Copy     string  `json:"copy"`
	TargetID *string `json:"target_id"`
}

// HomeSummaryResponse matches components.schemas.HomeSummaryResponse.
type HomeSummaryResponse struct {
	SelectedDate       string         `json:"selected_date"`
	IsToday            bool           `json:"is_today"`
	Stats              DayCareStats   `json:"stats"`
	LastFeed           *CareRecord    `json:"last_feed"`
	ActiveSleep        *CareRecord    `json:"active_sleep"`
	LastCompletedSleep *CareRecord    `json:"last_completed_sleep"`
	LastWakeAt         *time.Time     `json:"last_wake_at"`
	Reminders          []HomeReminder `json:"reminders"`
	RecentRecords      []CareRecord   `json:"recent_records"`
}

// SyncResponse matches GET /babies/{babyId}/sync 200 payload.
type SyncResponse struct {
	ServerTime       time.Time    `json:"server_time"`
	NextSince        time.Time    `json:"next_since"`
	NextSinceID      string       `json:"next_since_id"`
	HasMore          bool         `json:"has_more"`
	UpsertedRecords  []CareRecord `json:"upserted_records"`
	DeletedRecordIDs []string     `json:"deleted_record_ids"`
	ActiveSleep      *CareRecord  `json:"active_sleep"`
	CustomTags       []CustomTag  `json:"custom_tags"`
}

// VaccineRecord matches components.schemas.VaccineRecord.
type VaccineRecord struct {
	ID              string     `json:"id"`
	BabyID          string     `json:"baby_id"`
	CatalogID       *string    `json:"catalog_id"`
	VaccineName     string     `json:"vaccine_name"`
	IsFree          bool       `json:"is_free"`
	DoseNumber      int        `json:"dose_number"`
	TotalDoses      int        `json:"total_doses"`
	IsCustom        bool       `json:"is_custom"`
	Status          string     `json:"status"`
	DisplayStatus   string     `json:"display_status"`
	ScheduledDate   string     `json:"scheduled_date"`
	ActualDate      *string    `json:"actual_date"`
	ClinicName      *string    `json:"clinic_name"`
	BatchNumber     *string    `json:"batch_number"`
	ReactionNote    *string    `json:"reaction_note"`
	SpecialReminder *string    `json:"special_reminder"`
	ClientRef       *string    `json:"client_ref"`
	UpdatedAt       *time.Time `json:"updated_at,omitempty"`
}

// VaccineCounts matches GET /babies/{babyId}/vaccines counts object.
type VaccineCounts struct {
	Overdue   int `json:"overdue"`
	Pending   int `json:"pending"`
	Scheduled int `json:"scheduled"`
	Completed int `json:"completed"`
	Skipped   int `json:"skipped"`
}

// MedicalReportResponse matches components.schemas.MedicalReportResponse.
type MedicalReportResponse struct {
	Baby               BabyProfile                `json:"baby"`
	StartDate          string                     `json:"start_date"`
	EndDate            string                     `json:"end_date"`
	GeneratedAt        time.Time                  `json:"generated_at"`
	RecorderNames      []string                   `json:"recorder_names"`
	DailyMilk          []DailyMilkItem            `json:"daily_milk"`
	DailySleep         []DailySleepItem           `json:"daily_sleep"`
	StoolColorSummary  []StoolColorItem           `json:"stool_color_summary"`
	TemperatureRecords []TempReportItem           `json:"temperature_records"`
	SkinRecords        []SkinReportItem           `json:"skin_records"`
	LatestGrowth       *MedicalGrowthSummary      `json:"latest_growth"`
	HealthDocuments    []HealthReportDocumentItem `json:"health_documents"`
}

type DailyMilkItem struct {
	Date          string `json:"date"`
	TotalMl       int    `json:"total_ml"`
	BreastMinutes int    `json:"breast_minutes"`
}

type DailySleepItem struct {
	Date         string `json:"date"`
	TotalMinutes int    `json:"total_minutes"`
}

type StoolColorItem struct {
	Color      string `json:"color"`
	Count      int    `json:"count"`
	IsAbnormal bool   `json:"is_abnormal"`
}

type TempReportItem struct {
	At    time.Time `json:"at"`
	TempC float64   `json:"temp_c"`
	Note  *string   `json:"note"`
}

type SkinReportItem struct {
	At       time.Time `json:"at"`
	Text     string    `json:"text"`
	IsCustom bool      `json:"is_custom"`
}

// FeedbackReplyItem represents a single reply on a feedback ticket.
type FeedbackReplyItem struct {
	ID          string    `json:"id"`
	AuthorLabel string    `json:"author_label"`
	Content     string    `json:"content"`
	CreatedAt   time.Time `json:"created_at"`
}

// FeedbackTicket matches components.schemas.FeedbackTicket.
type FeedbackTicket struct {
	ID        string              `json:"id"`
	TicketNo  string              `json:"ticket_no"`
	Category  string              `json:"category"`
	Content   string              `json:"content"`
	Status    string              `json:"status"`
	Replies   []FeedbackReplyItem `json:"replies"`
	CreatedAt time.Time           `json:"created_at"`
}

// SensitiveActionGuard matches components.schemas.SensitiveActionGuard.
type SensitiveActionGuard struct {
	Reason        string `json:"reason"`
	AdminPassword string `json:"admin_password"`
	Ack           bool   `json:"ack"`
}

// AdminUserItem matches components.schemas.AdminUserItem.
type AdminUserItem struct {
	ID                 string     `json:"id"`
	Name               string     `json:"name"`
	Email              string     `json:"email"`
	Role               string     `json:"role"`
	TwoFAEnabled       bool       `json:"twofa_enabled"`
	Status             string     `json:"status"`
	LastLoginAt        *time.Time `json:"last_login_at"`
	LastLoginIP        *string    `json:"last_login_ip"`
	MustChangePassword bool       `json:"must_change_password"`
	PasswordUpdatedAt  *time.Time `json:"password_updated_at"`
	HasBusinessHistory bool       `json:"has_business_history"`
	CanDelete          bool       `json:"can_delete"`
}

// AdminCreateResult matches components.schemas.AdminCreateResult.
type AdminCreateResult struct {
	Admin     AdminUserItem `json:"admin"`
	SetupURL  string        `json:"setup_url"`
	ExpiresAt time.Time     `json:"expires_at"`
}

// AdminAuthResponse matches components.schemas.AdminAuthResponse.
type AdminAuthResponse struct {
	Tokens AuthTokens    `json:"tokens"`
	Admin  AdminUserItem `json:"admin"`
}

// UpdateAdminMeRequest matches components.schemas.UpdateAdminMeRequest.
type UpdateAdminMeRequest struct {
	Name            *string `json:"name"`
	Email           *string `json:"email"`
	CurrentPassword string  `json:"current_password"`
}

// AdminReauthRequest matches components.schemas.AdminReauthRequest.
type AdminReauthRequest struct {
	AdminPassword string `json:"admin_password"`
	Reason        string `json:"reason"`
	Ack           bool   `json:"ack"`
}

// FamilyPurgeRequest matches components.schemas.FamilyPurgeRequest.
type FamilyPurgeRequest struct {
	ConfirmFamilyCode string `json:"confirm_family_code"`
	AdminPassword     string `json:"admin_password"`
	Reason            string `json:"reason"`
	ReasonDetail      string `json:"reason_detail"`
	Ack               bool   `json:"ack"`
}

// ServiceHealthNode matches components.schemas.ServiceHealthNode.
type ServiceHealthNode struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Backend   string `json:"backend"`
	State     string `json:"state"`
	Meta      string `json:"meta"`
	LatencyMs *int   `json:"latency_ms,omitempty"`
}

// AdminDashboardResponse matches components.schemas.AdminDashboardResponse.
type AdminDashboardResponse struct {
	KPIs               DashboardKPIs       `json:"kpis"`
	Services           []ServiceHealthNode `json:"services"`
	RecordDistribution []RecordDistItem    `json:"record_distribution"`
	DailyTrends        []DailyTrendItem    `json:"daily_trends"`
}

type DashboardKPIs struct {
	TotalFamilies    int `json:"total_families"`
	Active7DFamilies int `json:"active_7d_families"`
	TodayRecords     int `json:"today_records"`
	PendingFeedback  int `json:"pending_feedback"`
}

type RecordDistItem struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
}

type DailyTrendItem struct {
	Date           string `json:"date"`
	RecordsCount   int    `json:"records_count"`
	ActiveFamilies int    `json:"active_families"`
}

// AdminServicesResponse matches components.schemas.AdminServicesResponse.
type AdminServicesResponse struct {
	VersionInfo VersionInfoItem     `json:"version_info"`
	Nodes       []ServiceHealthNode `json:"nodes"`
	CronJobs    []CronJobItem       `json:"cron_jobs"`
}

type VersionInfoItem struct {
	Version          string `json:"version"`
	BuildTime        string `json:"build_time"`
	MigrationVersion string `json:"migration_version"`
	LastDeployer     string `json:"last_deployer"`
}

type CronJobItem struct {
	Name       string     `json:"name"`
	Frequency  string     `json:"frequency"`
	LastRunAt  *time.Time `json:"last_run_at"`
	NextRunAt  *time.Time `json:"next_run_at"`
	DurationMs *int       `json:"duration_ms"`
	Status     string     `json:"status"`
}

// OpsRequest matches components.schemas.OpsRequest.
type OpsRequest struct {
	ID              string     `json:"id"`
	RequestType     string     `json:"request_type"`
	TargetID        *string    `json:"target_id"`
	Reason          string     `json:"reason"`
	Status          string     `json:"status"`
	RequestedBy     string     `json:"requested_by"`
	RequestedByName string     `json:"requested_by_name"`
	ApprovedBy      *string    `json:"approved_by"`
	ApprovedByName  *string    `json:"approved_by_name"`
	ApprovedAt      *time.Time `json:"approved_at"`
	CompletedAt     *time.Time `json:"completed_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// InfraTestResult matches components.schemas.InfraTestResult.
type InfraTestResult struct {
	OK        bool   `json:"ok"`
	LatencyMs int    `json:"latency_ms"`
	Message   string `json:"message"`
}

// AdminDatabaseResponse matches components.schemas.AdminDatabaseResponse.
type AdminDatabaseResponse struct {
	Config  DatabaseConfigView  `json:"config"`
	Metrics DatabaseMetricsView `json:"metrics"`
	Backups []DatabaseBackup    `json:"backups"`
}

type DatabaseConfigView struct {
	Engine             string `json:"engine"`
	EngineVersion      string `json:"engine_version"`
	Host               string `json:"host"`
	Port               int    `json:"port"`
	DBName             string `json:"db_name"`
	DBUser             string `json:"db_user"`
	SSLMode            string `json:"ssl_mode"`
	PoolMin            int    `json:"pool_min"`
	PoolMax            int    `json:"pool_max"`
	PoolSummary        string `json:"pool_summary"`
	MigrationVersion   string `json:"migration_version"`
	PendingRestart     bool   `json:"pending_restart"`
	PasswordConfigured bool   `json:"password_configured"`
	SecretSource       string `json:"secret_source"`
	UpdatedSummary     string `json:"updated_summary,omitempty"`
}

type DatabaseMetricsView struct {
	ActiveConnections int   `json:"active_connections"`
	MaxConnections    int   `json:"max_connections"`
	DBSizeBytes       int64 `json:"db_size_bytes"`
	AvgQueryMs        int   `json:"avg_query_ms"`
	SlowQueries24h    int   `json:"slow_queries_24h"`
}

type DatabaseBackup struct {
	ID         string    `json:"id"`
	BackupType string    `json:"backup_type"`
	SizeBytes  int64     `json:"size_bytes"`
	DurationMs int       `json:"duration_ms"`
	Status     string    `json:"status"`
	StartedAt  time.Time `json:"started_at"`
}

// AdminStorageResponse matches components.schemas.AdminStorageResponse.
type AdminStorageResponse struct {
	Backend      string             `json:"backend,omitempty"`
	Status       string             `json:"status,omitempty"`
	ConfigSource string             `json:"config_source,omitempty"`
	EnvOverrides []string           `json:"env_overrides,omitempty"`
	Config       StorageConfigView  `json:"config"`
	Metrics      StorageMetricsView `json:"metrics"`
}

type StorageConfigView struct {
	Local               *StorageLocalView `json:"local,omitempty"`
	S3                  *StorageS3View    `json:"s3,omitempty"`
	Vendor              string            `json:"vendor"`
	Bucket              string            `json:"bucket"`
	Endpoint            string            `json:"endpoint"`
	PublicEndpoint      string            `json:"public_endpoint"`
	Region              string            `json:"region"`
	UsePathStyle        bool              `json:"use_path_style"`
	CDNDomain           *string           `json:"cdn_domain"`
	SignedURLTTLMinutes int               `json:"signed_url_ttl_minutes"`
	MaxFileMB           int               `json:"max_file_mb"`
	AllowedTypes        string            `json:"allowed_types"`
	AccessKeyMasked     string            `json:"access_key_masked"`
	AccessKeyConfigured bool              `json:"access_key_configured"`
	SecretConfigured    bool              `json:"secret_configured"`
	SecretSource        string            `json:"secret_source"`
	UpdatedSummary      string            `json:"updated_summary,omitempty"`
}

type StorageLocalView struct {
	RootDir             string `json:"root_dir"`
	MaxFileMB           int    `json:"max_file_mb"`
	SignedURLTTLMinutes int    `json:"signed_url_ttl_minutes"`
}

type StorageS3View struct {
	Vendor              *string `json:"vendor"`
	Endpoint            string  `json:"endpoint"`
	BucketMasked        string  `json:"bucket_masked"`
	Region              string  `json:"region"`
	UsePathStyle        bool    `json:"use_path_style"`
	AccessKeyMasked     *string `json:"access_key_masked"`
	SecretConfigured    bool    `json:"secret_configured"`
	MaxFileMB           int     `json:"max_file_mb"`
	SignedURLTTLMinutes int     `json:"signed_url_ttl_minutes"`
}

type StorageMetricsView struct {
	UsedBytes        int64  `json:"used_bytes"`
	QuotaBytes       int64  `json:"quota_bytes"`
	TotalFiles       int    `json:"total_files"`
	Uploads24hOK     int    `json:"uploads_24h_ok"`
	Uploads24hErr    int    `json:"uploads_24h_fail"`
	AvatarFiles      int    `json:"avatar_files"`
	ExportFiles      int    `json:"export_files"`
	DiaperPhotoFiles int    `json:"diaper_photo_files"`
	DiaryPhotoFiles  int    `json:"diary_photo_files"`
	AlbumFiles       int    `json:"album_files"`
	HealthPhotoFiles int    `json:"health_photo_files"`
	HealthDocFiles   int    `json:"health_document_files"`
	OrphanCount      int    `json:"orphan_count"`
	OrphanBytes      int64  `json:"orphan_bytes"`
	FreeDiskBytes    *int64 `json:"free_disk_bytes"`
	LocalFiles       int    `json:"local_files"`
	S3Files          int    `json:"s3_files"`
}

// StorageOrphanItem represents an orphan storage object in GET /admin/storage/orphans.
type StorageOrphanItem struct {
	ID         string    `json:"id"`
	FamilyName *string   `json:"family_name"`
	ObjectKey  string    `json:"object_key"`
	SizeBytes  int64     `json:"size_bytes"`
	CreatedAt  time.Time `json:"created_at"`
}

// AdminMessagingResponse matches components.schemas.AdminMessagingResponse.
type AdminMessagingResponse struct {
	SMTP            SMTPConfigView    `json:"smtp"`
	SMS             SMSConfigView     `json:"sms"`
	Stats24h        MessagingStats24h `json:"stats_24h"`
	RecentLogsTotal int               `json:"recent_logs_total"`
	RecentLogs      []MessagingLog    `json:"recent_logs"`
}

type SMTPConfigView struct {
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Encryption   string `json:"encryption"`
	SenderEmail  string `json:"sender_email"`
	SenderName   string `json:"sender_name"`
	BounceEmail  string `json:"bounce_email,omitempty"`
	Username     string `json:"username"`
	Configured   bool   `json:"configured"`
	SecretSource string `json:"secret_source"`
}

type SMSConfigView struct {
	Provider        string `json:"provider"`
	SignName        string `json:"sign_name"`
	TemplateCode    string `json:"template_code"`
	Region          string `json:"region"`
	Endpoint        string `json:"endpoint"`
	SDKAppID        string `json:"sdk_app_id"`
	AccessKeyMasked string `json:"access_key_masked"`
	Configured      bool   `json:"configured"`
	SecretSource    string `json:"secret_source"`
}

// AdminRedisResponse matches components.schemas.AdminRedisResponse.
type AdminRedisResponse struct {
	Status       string                 `json:"status"`
	LatencyMs    int                    `json:"latency_ms"`
	ErrorMessage *string                `json:"error_message,omitempty"`
	Config       AdminRedisConfigView   `json:"config"`
	Info         AdminRedisInfoView     `json:"info"`
	PrefixStats  []AdminRedisPrefixStat `json:"prefix_stats"`
}

type AdminRedisConfigView struct {
	Addr               string `json:"addr"`
	DB                 int    `json:"db"`
	PasswordConfigured bool   `json:"password_configured"`
}

type AdminRedisInfoView struct {
	Version               string  `json:"version"`
	Mode                  string  `json:"mode"`
	Role                  string  `json:"role"`
	UptimeSeconds         int64   `json:"uptime_seconds"`
	ConnectedClients      int     `json:"connected_clients"`
	BlockedClients        int     `json:"blocked_clients"`
	UsedMemoryBytes       int64   `json:"used_memory_bytes"`
	UsedMemoryHuman       string  `json:"used_memory_human"`
	UsedMemoryRSSBytes    int64   `json:"used_memory_rss_bytes"`
	MaxMemoryBytes        int64   `json:"maxmemory_bytes"`
	MemFragmentationRatio float64 `json:"mem_fragmentation_ratio"`
	TotalKeys             int64   `json:"total_keys"`
	OpsPerSec             int64   `json:"ops_per_sec"`
	KeyspaceHits          int64   `json:"keyspace_hits"`
	KeyspaceMisses        int64   `json:"keyspace_misses"`
	HitRatePercent        float64 `json:"hit_rate_percent"`
	EvictedKeys           int64   `json:"evicted_keys"`
	ExpiredKeys           int64   `json:"expired_keys"`
}

type AdminRedisPrefixStat struct {
	Prefix    string `json:"prefix"`
	Label     string `json:"label"`
	Count     int64  `json:"count"`
	Protected bool   `json:"protected"`
}

type AdminRedisKeyItem struct {
	Key        string `json:"key"`
	Category   string `json:"category"`
	Type       string `json:"type"`
	TTLSeconds int64  `json:"ttl_seconds"`
	Deletable  bool   `json:"deletable"`
}

type AdminRedisKeysResponse struct {
	TotalScanned int                 `json:"total_scanned"`
	Items        []AdminRedisKeyItem `json:"items"`
}

type MessagingStats24h struct {
	EmailSent    int `json:"email_sent"`
	EmailFailed  int `json:"email_failed"`
	SMSSent      int `json:"sms_sent"`
	AvgLatencyMs int `json:"avg_latency_ms"`
}

type MessagingLog struct {
	ID              string    `json:"id"`
	Channel         string    `json:"channel"`
	RecipientMasked string    `json:"recipient_masked"`
	TemplateCode    string    `json:"template_code"`
	Status          string    `json:"status"`
	LatencyMs       *int      `json:"latency_ms"`
	CreatedAt       time.Time `json:"created_at"`
}

// AdminFamilyListItem matches components.schemas.AdminFamilyListItem.
type AdminFamilyListItem struct {
	FamilyCode   string    `json:"family_code"`
	Name         string    `json:"name"`
	BabyNickname *string   `json:"baby_nickname"`
	BabyAgeLabel *string   `json:"baby_age_label"`
	MembersCount int       `json:"members_count"`
	RecordsCount int       `json:"records_count"`
	Status       string    `json:"status"`
	RegisteredAt time.Time `json:"registered_at"`
	LastActiveAt time.Time `json:"last_active_at"`
}

// AdminFamilyDetail matches components.schemas.AdminFamilyDetail.
type AdminFamilyDetail struct {
	Summary            AdminFamilyListItem    `json:"summary"`
	Baby               *BabyProfile           `json:"baby"`
	Members            []MemberSummary        `json:"members"`
	WeekStats          AdminFamilyWeekStats   `json:"week_stats"`
	LatestMemberInvite *AdminMemberInviteItem `json:"latest_member_invite"`
	RecentResets       []PasswordResetSummary `json:"recent_resets"`
}

type AdminFamilyWeekStats struct {
	FeedCount   int     `json:"feed_count"`
	DiaperCount int     `json:"diaper_count"`
	SleepHours  float64 `json:"sleep_hours"`
	TempCount   int     `json:"temp_count"`
}

// PasswordResetSummary matches components.schemas.PasswordResetSummary.
type PasswordResetSummary struct {
	ID             string    `json:"id"`
	ResetNo        string    `json:"reset_no"`
	MemberUsername string    `json:"member_username"`
	Reason         string    `json:"reason"`
	Status         string    `json:"status"`
	CreatedByName  string    `json:"created_by_name"`
	ExpiresAt      time.Time `json:"expires_at"`
	CreatedAt      time.Time `json:"created_at"`
}

// PasswordResetResult matches components.schemas.PasswordResetResult.
type PasswordResetResult struct {
	Summary      PasswordResetSummary `json:"summary"`
	TempPassword string               `json:"temp_password"`
	ResetURL     string               `json:"reset_url"`
}

// AdminMemberInviteItem matches components.schemas.AdminMemberInviteItem.
type AdminMemberInviteItem struct {
	ID             string    `json:"id"`
	TokenPreview   string    `json:"token_preview"`
	FamilyName     string    `json:"family_name"`
	FamilyCode     string    `json:"family_code"`
	MemberUsername string    `json:"member_username"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
	ExpiresAt      time.Time `json:"expires_at"`
}

// RegistrationRateLimitPolicy represents configurable registration rate limits.
type RegistrationRateLimitPolicy struct {
	Enabled     bool `json:"enabled"`
	WindowHours int  `json:"window_hours"`
	MaxPerIP    int  `json:"max_per_ip"`
	MaxPerEmail int  `json:"max_per_email"`
}

// AdminRegistrationPolicy matches components.schemas.AdminRegistrationPolicy.
type AdminRegistrationPolicy struct {
	OpenRegistration     bool           `json:"open_registration"`
	ClosedTip            string         `json:"closed_tip"`
	KeepIssuedInvites    bool           `json:"keep_issued_invites"`
	KeepJoinEntry        bool           `json:"keep_join_entry"`
	EmailVerifyEnabled   bool           `json:"email_verify_enabled"`
	SMSVerifyEnabled     bool           `json:"sms_verify_enabled"`
	RateLimitEnabled     bool           `json:"rate_limit_enabled"`
	RateLimitWindowHours int            `json:"rate_limit_window_hours"`
	RateLimitMaxPerIP    int            `json:"rate_limit_max_per_ip"`
	RateLimitMaxPerEmail int            `json:"rate_limit_max_per_email"`
	RecentLogs           []AuditLogItem `json:"recent_logs"`
}

// RegistrationInviteItem matches components.schemas.RegistrationInviteItem.
type RegistrationInviteItem struct {
	ID               string    `json:"id"`
	InviteNo         string    `json:"invite_no"`
	Code             string    `json:"code"`
	InviteURL        string    `json:"invite_url"`
	Note             string    `json:"note"`
	MaxUses          int       `json:"max_uses"`
	UsedCount        int       `json:"used_count"`
	RemainingUses    int       `json:"remaining_uses"`
	State            string    `json:"state"`
	DisplayStatus    string    `json:"display_status"`
	CreatedByName    string    `json:"created_by_name"`
	ExpiresAt        time.Time `json:"expires_at"`
	CreatedAt        time.Time `json:"created_at"`
	RedeemedFamilies []string  `json:"redeemed_families"`
}

// RegInviteStats represents the stats summary in GET /admin/registration/invites.
type RegInviteStats struct {
	UsableCount      int `json:"usable_count"`
	RedeemedFamilies int `json:"redeemed_families"`
	RemainingUses    int `json:"remaining_uses"`
	Expiring24h      int `json:"expiring_24h"`
}

// VaccineCatalogItem matches components.schemas.VaccineCatalogItem.
type VaccineCatalogItem struct {
	ID                   string  `json:"id"`
	Code                 string  `json:"code"`
	Name                 string  `json:"name"`
	IsFree               bool    `json:"is_free"`
	TotalDoses           int     `json:"total_doses"`
	RecommendedAgeDesc   string  `json:"recommended_age_desc"`
	DoseScheduleMonths   []int   `json:"dose_schedule_months"`
	ApplicablePopulation string  `json:"applicable_population"`
	IsEnabled            bool    `json:"is_enabled"`
	Note                 *string `json:"note"`
	SpecialReminder      *string `json:"special_reminder"`
}

// CreateVaccineCatalogRequest matches components.schemas.CreateVaccineCatalogRequest.
type CreateVaccineCatalogRequest struct {
	Code                 string  `json:"code"`
	Name                 string  `json:"name"`
	IsFree               bool    `json:"is_free"`
	TotalDoses           int     `json:"total_doses"`
	RecommendedAgeDesc   string  `json:"recommended_age_desc"`
	DoseScheduleMonths   []int   `json:"dose_schedule_months"`
	ApplicablePopulation string  `json:"applicable_population"`
	IsEnabled            *bool   `json:"is_enabled"`
	Note                 *string `json:"note"`
	SpecialReminder      *string `json:"special_reminder"`
}

// UpdateVaccineCatalogRequest matches components.schemas.UpdateVaccineCatalogRequest.
type UpdateVaccineCatalogRequest struct {
	Name                 *string `json:"name"`
	IsFree               *bool   `json:"is_free"`
	TotalDoses           *int    `json:"total_doses"`
	RecommendedAgeDesc   *string `json:"recommended_age_desc"`
	DoseScheduleMonths   *[]int  `json:"dose_schedule_months"`
	ApplicablePopulation *string `json:"applicable_population"`
	IsEnabled            *bool   `json:"is_enabled"`
	Note                 *string `json:"note"`
	SpecialReminder      *string `json:"special_reminder"`
}

// AdminFeedbackTicket matches components.schemas.AdminFeedbackTicket.
type AdminFeedbackTicket struct {
	ID                  string              `json:"id"`
	TicketNo            string              `json:"ticket_no"`
	ContactName         *string             `json:"contact_name"`
	FamilyName          string              `json:"family_name"`
	FamilyCode          string              `json:"family_code"`
	Category            string              `json:"category"`
	Content             string              `json:"content"`
	HasScreenshots      bool                `json:"has_screenshots"`
	ScreenshotObjectIDs []string            `json:"screenshot_object_ids"`
	Status              string              `json:"status"`
	InternalNote        *string             `json:"internal_note"`
	Replies             []FeedbackReplyItem `json:"replies"`
	CreatedAt           time.Time           `json:"created_at"`
}

// FeedbackStatusCounts represents counts in GET /admin/feedback.
type FeedbackStatusCounts struct {
	All        int `json:"all"`
	Pending    int `json:"pending"`
	InProgress int `json:"in_progress"`
	Resolved   int `json:"resolved"`
}

// AuditLogItem matches components.schemas.AuditLogItem.
type AuditLogItem struct {
	ID          string    `json:"id"`
	ActorLabel  string    `json:"actor_label"`
	Module      string    `json:"module"`
	TargetLabel string    `json:"target_label"`
	Action      string    `json:"action"`
	RiskLevel   string    `json:"risk_level"`
	Reason      *string   `json:"reason"`
	IPAddress   *string   `json:"ip_address"`
	CreatedAt   time.Time `json:"created_at"`
}

// SitePublicSettings holds public homepage and dynamic admin path configuration.
type SitePublicSettings struct {
	AdminPath          string `json:"admin_path"`
	BrandTitle         string `json:"site_brand_title"`
	HeroSubtitle       string `json:"site_hero_subtitle"`
	IOSDownloadURL     string `json:"site_ios_download_url"`
	AndroidDownloadURL string `json:"site_android_download_url"`
	AppVersion         string `json:"site_app_version"`
	ReleaseNotes       string `json:"site_release_notes"`
	WeChatMiniappTip   string `json:"site_wechat_miniapp_tip"`
	ICPRecord          string `json:"site_icp_record"`
	PoliceRecord       string `json:"site_police_record"`
	ContactEmail       string `json:"site_contact_email"`
}

// AdminSystemSettings matches components.schemas.AdminSystemSettings.
type AdminSystemSettings struct {
	ServerID                    string   `json:"server_id,omitempty"`
	DisplayName                 string   `json:"display_name,omitempty"`
	LANBaseURL                  *string  `json:"lan_base_url"`
	WANBaseURL                  *string  `json:"wan_base_url"`
	ConnectQRPayload            string   `json:"connect_qr_payload,omitempty"`
	EnvOverrides                []string `json:"env_overrides,omitempty"`
	NotifyFeedback              bool     `json:"notify_feedback"`
	NotifyInvite                bool     `json:"notify_invite"`
	NotifyFamily                bool     `json:"notify_family"`
	NotifyBackupFailure         bool     `json:"notify_backup_failure"`
	NotifyCertExpiring          bool     `json:"notify_cert_expiring"`
	DisabledFamilyRetentionDays int      `json:"disabled_family_retention_days"`
	AdminPath                   string   `json:"admin_path"`
	SiteBrandTitle              string   `json:"site_brand_title"`
	SiteHeroSubtitle            string   `json:"site_hero_subtitle"`
	SiteIOSDownloadURL          string   `json:"site_ios_download_url"`
	SiteAndroidDownloadURL      string   `json:"site_android_download_url"`
	SiteAppVersion              string   `json:"site_app_version"`
	SiteReleaseNotes            string   `json:"site_release_notes"`
	SiteWeChatMiniappTip        string   `json:"site_wechat_miniapp_tip"`
	SiteICPRecord               string   `json:"site_icp_record"`
	SitePoliceRecord            string   `json:"site_police_record"`
	SiteContactEmail            string   `json:"site_contact_email"`
}

// UpdateAdminSystemSettingsRequest matches components.schemas.UpdateAdminSystemSettingsRequest.
type UpdateAdminSystemSettingsRequest struct {
	DisplayName                 *string `json:"display_name"`
	LANBaseURL                  *string `json:"lan_base_url"`
	WANBaseURL                  *string `json:"wan_base_url"`
	NotifyFeedback              *bool   `json:"notify_feedback"`
	NotifyInvite                *bool   `json:"notify_invite"`
	NotifyFamily                *bool   `json:"notify_family"`
	NotifyBackupFailure         *bool   `json:"notify_backup_failure"`
	NotifyCertExpiring          *bool   `json:"notify_cert_expiring"`
	DisabledFamilyRetentionDays *int    `json:"disabled_family_retention_days"`
	AdminPath                   *string `json:"admin_path"`
	SiteBrandTitle              *string `json:"site_brand_title"`
	SiteHeroSubtitle            *string `json:"site_hero_subtitle"`
	SiteIOSDownloadURL          *string `json:"site_ios_download_url"`
	SiteAndroidDownloadURL      *string `json:"site_android_download_url"`
	SiteAppVersion              *string `json:"site_app_version"`
	SiteReleaseNotes            *string `json:"site_release_notes"`
	SiteWeChatMiniappTip        *string `json:"site_wechat_miniapp_tip"`
	SiteICPRecord               *string `json:"site_icp_record"`
	SitePoliceRecord            *string `json:"site_police_record"`
	SiteContactEmail            *string `json:"site_contact_email"`
}

// JWT claims and context principals.
type MemberPrincipal struct {
	MemberID     string
	FamilyID     string
	FamilyCode   string
	Username     string
	Role         string
	TokenVersion int64
}

type AdminPrincipal struct {
	AdminID            string
	Email              string
	Name               string
	Role               string
	TokenVersion       int64
	TwoFASetupRequired bool
	Scope              string
}
