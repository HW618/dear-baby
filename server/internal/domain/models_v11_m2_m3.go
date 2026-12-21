package domain

import "time"

// MediaAttachment represents an active presigned media object linked to a record or diary entry.
type MediaAttachment struct {
	StorageObjectID string  `json:"storage_object_id"`
	Bucket          string  `json:"-"`
	ObjectKey       string  `json:"-"`
	ContentType     string  `json:"content_type"`
	SizeBytes       int64   `json:"size_bytes"`
	URL             string  `json:"url"`
	ThumbURL        *string `json:"thumb_url"`
	ThumbStatus     string  `json:"thumb_status"`
	MediaType       string  `json:"media_type,omitempty"`
}

// ObjectUploadURLResponse is returned by presigned upload URL endpoints.
type ObjectUploadURLResponse struct {
	StorageObjectID  string `json:"storage_object_id"`
	ObjectKey        string `json:"object_key"`
	UploadURL        string `json:"upload_url"`
	ExpiresInSeconds int    `json:"expires_in_seconds"`
}

// CreateBabyRequest represents M3 multi-baby creation.
type CreateBabyRequest struct {
	Nickname         string   `json:"nickname"`
	FullName         *string  `json:"full_name"`
	Gender           string   `json:"gender"`
	Birthday         string   `json:"birthday"`
	ExpectedBirthday *string  `json:"expected_birthday"`
	BloodType        *string  `json:"blood_type"`
	Allergies        *string  `json:"allergies"`
	BirthWeightKg    *float64 `json:"birth_weight_kg"`
	BirthLengthCm    *float64 `json:"birth_length_cm"`
	FeedingMode      *string  `json:"feeding_mode"`
	Note             *string  `json:"note"`
	SetDefault       bool     `json:"set_default"`
	PrivacyConsent   bool     `json:"privacy_consent"`
}

// QRLoginSessionCreated is returned by POST /public/auth/qr/sessions.
type QRLoginSessionCreated struct {
	QRSessionID      string    `json:"qr_session_id"`
	QRToken          string    `json:"qr_token"`
	QRPayload        string    `json:"qr_payload"`
	Status           string    `json:"status"`
	ExpiresInSeconds int       `json:"expires_in_seconds"`
	ExpiresAt        time.Time `json:"expires_at"`
}

// QRLoginPollResponse is returned by GET /public/auth/qr/sessions/{qrSessionId}.
type QRLoginPollResponse struct {
	QRSessionID       string               `json:"qr_session_id"`
	Status            string               `json:"status"`
	ScannedByUsername *string              `json:"scanned_by_username,omitempty"`
	AuthSession       *AuthSessionResponse `json:"auth_session,omitempty"`
}

// QRScanPreviewResponse is returned by POST /auth/qr/scan.
type QRScanPreviewResponse struct {
	QRSessionID    string          `json:"qr_session_id"`
	Status         string          `json:"status"`
	DeviceName     string          `json:"device_name"`
	Platform       string          `json:"platform"`
	AllowedMembers []MemberSummary `json:"allowed_members"`
}

// WechatBindingItem represents an OAuth binding for a member.
type WechatBindingItem struct {
	ID           string    `json:"id"`
	Provider     string    `json:"provider"`
	OpenIDMasked string    `json:"open_id_masked"`
	Nickname     *string   `json:"nickname"`
	CreatedAt    time.Time `json:"created_at"`
}

// WechatLoginCandidate represents a selectable family/member account bound to the same WeChat openid.
type WechatLoginCandidate struct {
	FamilyID   string `json:"family_id"`
	FamilyCode string `json:"family_code"`
	FamilyName string `json:"family_name"`
	MemberID   string `json:"member_id"`
	Username   string `json:"username"`
	Role       string `json:"role"`
}

// WechatLoginResponse is returned by POST /public/auth/wechat-login.
type WechatLoginResponse struct {
	Status      string                 `json:"status"`
	AuthSession *AuthSessionResponse   `json:"auth_session,omitempty"`
	Candidates  []WechatLoginCandidate `json:"candidates,omitempty"`
}

// VoiceParsedDraft represents a structured care action parsed from voice or quick text.
type VoiceParsedDraft struct {
	ClientRecordID    string         `json:"client_record_id,omitempty"`
	Action            string         `json:"action"` // create_care | start_sleep | stop_sleep
	Category          string         `json:"category"`
	SubType           string         `json:"sub_type"`
	StartTime         time.Time      `json:"start_time"`
	EndTime           *time.Time     `json:"end_time,omitempty"`
	DetailPayload     map[string]any `json:"detail_payload"`
	Note              *string        `json:"note,omitempty"`
	Tags              []string       `json:"tags,omitempty"`
	Confidence        float64        `json:"confidence"`
	Summary           string         `json:"summary"`
	NeedsConfirmation bool           `json:"needs_confirmation"`
	ConfirmReason     *string        `json:"confirm_reason,omitempty"`
}

// VoiceQuickRecordResponse is returned by POST /babies/{babyId}/voice-records.
type VoiceQuickRecordResponse struct {
	Transcript    string             `json:"transcript"`
	Provider      string             `json:"provider"`
	Status        string             `json:"status"` // saved | needs_confirmation | partial
	SavedRecords  []CareRecord       `json:"saved_records"`
	PendingDrafts []VoiceParsedDraft `json:"pending_drafts"`
}

// GrowthMeasurement represents a weight/height/head circumference measurement.
type GrowthMeasurement struct {
	ID               string    `json:"id"`
	BabyID           string    `json:"baby_id"`
	CreatorID        string    `json:"creator_id"`
	CreatorName      string    `json:"creator_name"`
	MeasuredAt       time.Time `json:"measured_at"`
	AgeMonths        float64   `json:"age_months"`
	WeightKg         *float64  `json:"weight_kg"`
	HeightCm         *float64  `json:"height_cm"`
	HeadCm           *float64  `json:"head_cm"`
	WeightPercentile *float64  `json:"weight_percentile"`
	HeightPercentile *float64  `json:"height_percentile"`
	HeadPercentile   *float64  `json:"head_percentile"`
	Note             *string   `json:"note"`
	Version          int64     `json:"version"`
	IsDeleted        bool      `json:"is_deleted"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// CreateGrowthMeasurementRequest represents POST /babies/{babyId}/growth/measurements.
type CreateGrowthMeasurementRequest struct {
	ID         string    `json:"id"`
	MeasuredAt time.Time `json:"measured_at"`
	WeightKg   *float64  `json:"weight_kg"`
	HeightCm   *float64  `json:"height_cm"`
	HeadCm     *float64  `json:"head_cm"`
	Note       *string   `json:"note"`
}

// UpdateGrowthMeasurementRequest represents PATCH /babies/{babyId}/growth/measurements/{measurementId}.
type UpdateGrowthMeasurementRequest struct {
	MeasuredAt  *time.Time `json:"measured_at"`
	WeightKg    *float64   `json:"weight_kg"`
	HeightCm    *float64   `json:"height_cm"`
	HeadCm      *float64   `json:"head_cm"`
	Note        *string    `json:"note"`
	ClearWeight bool       `json:"-"`
	ClearHeight bool       `json:"-"`
	ClearHead   bool       `json:"-"`
	ClearNote   bool       `json:"-"`
}

// WHOCurvePoint is a single age anchor point on WHO reference curves.
type WHOCurvePoint struct {
	AgeMonths float64 `json:"age_months"`
	P3        float64 `json:"p3"`
	P15       float64 `json:"p15"`
	P50       float64 `json:"p50"`
	P85       float64 `json:"p85"`
	P97       float64 `json:"p97"`
}

// BabyCurvePoint is a single baby measurement plotted on the WHO curve.
type BabyCurvePoint struct {
	MeasurementID   string    `json:"measurement_id"`
	MeasuredAt      time.Time `json:"measured_at"`
	AgeMonths       float64   `json:"age_months"`
	Value           float64   `json:"value"`
	ZScore          *float64  `json:"z_score"`
	Percentile      *float64  `json:"percentile"`
	IsBirthBaseline bool      `json:"is_birth_baseline"`
}

// GrowthCurvesResponse is returned by GET /babies/{babyId}/growth/curves.
type GrowthCurvesResponse struct {
	BabyID              string           `json:"baby_id"`
	Gender              string           `json:"gender"`
	Metric              string           `json:"metric"`
	Unit                string           `json:"unit"`
	UseCorrectedAge     bool             `json:"use_corrected_age"`
	CorrectedAgeApplied bool             `json:"corrected_age_applied"`
	Notice              *string          `json:"notice,omitempty"`
	WHOReference        []WHOCurvePoint  `json:"who_reference"`
	BabyPoints          []BabyCurvePoint `json:"baby_points"`
}

// MedicalGrowthSummary embeds latest growth measurement in MedicalReportResponse.
type MedicalGrowthSummary struct {
	MeasuredAt       time.Time `json:"measured_at"`
	WeightKg         *float64  `json:"weight_kg"`
	WeightPercentile *float64  `json:"weight_percentile"`
	HeightCm         *float64  `json:"height_cm"`
	HeightPercentile *float64  `json:"height_percentile"`
	HeadCm           *float64  `json:"head_cm"`
	HeadPercentile   *float64  `json:"head_percentile"`
}

// MilestoneCatalogItem represents a milestone reference item with optional achieved status.
type MilestoneCatalogItem struct {
	ID              string  `json:"id"`
	Code            string  `json:"code"`
	Title           string  `json:"title"`
	StageLabel      string  `json:"stage_label"`
	MinMonth        int     `json:"min_month"`
	MaxMonth        int     `json:"max_month"`
	Description     *string `json:"description"`
	SortOrder       int     `json:"sort_order"`
	IsEnabled       bool    `json:"is_enabled"`
	Achieved        bool    `json:"achieved"`
	AchievedEntryID *string `json:"achieved_entry_id,omitempty"`
	AchievedDate    *string `json:"achieved_date,omitempty"`
}

// GrowthDiaryEntry represents a milestone or family wish entry.
type GrowthDiaryEntry struct {
	ID          string            `json:"id"`
	BabyID      string            `json:"baby_id"`
	CreatorID   string            `json:"creator_id"`
	CreatorName string            `json:"creator_name"`
	EntryType   string            `json:"entry_type"` // milestone | wish
	CatalogCode *string           `json:"catalog_code"`
	EntryDate   string            `json:"entry_date"`
	Title       string            `json:"title"`
	Content     *string           `json:"content"`
	Photos      []MediaAttachment `json:"photos"`
	AlbumRefs   []string          `json:"album_refs"`
	Version     int64             `json:"version"`
	IsDeleted   bool              `json:"is_deleted"`
	UpdatedAt   time.Time         `json:"updated_at"`
}

// DiaryListResponse is returned by GET /babies/{babyId}/diary.
type DiaryListResponse struct {
	Milestones []MilestoneCatalogItem `json:"milestones"`
	Entries    []GrowthDiaryEntry     `json:"entries"`
	NextCursor *string                `json:"next_cursor,omitempty"`
}

// CreateDiaryEntryRequest represents POST /babies/{babyId}/diary.
type CreateDiaryEntryRequest struct {
	ID             string   `json:"id"`
	EntryType      string   `json:"entry_type"`
	CatalogCode    *string  `json:"catalog_code"`
	EntryDate      string   `json:"entry_date"`
	Title          string   `json:"title"`
	Content        *string  `json:"content"`
	PhotoObjectIDs []string `json:"photo_object_ids"`
	AlbumRefs      []string `json:"album_refs"`
}

// UpdateDiaryEntryRequest represents PATCH /babies/{babyId}/diary/{entryId}.
type UpdateDiaryEntryRequest struct {
	EntryDate      *string   `json:"entry_date"`
	Title          *string   `json:"title"`
	Content        *string   `json:"content"`
	PhotoObjectIDs *[]string `json:"photo_object_ids"`
	AlbumRefs      *[]string `json:"album_refs"`
	ClearContent   bool      `json:"-"`
}

// GrowthSyncResponse is returned by GET /babies/{babyId}/growth/sync.
type GrowthSyncResponse struct {
	ServerTime            time.Time           `json:"server_time"`
	NextSince             time.Time           `json:"next_since"`
	NextSinceID           string              `json:"next_since_id"`
	HasMore               bool                `json:"has_more"`
	UpsertedMeasurements  []GrowthMeasurement `json:"upserted_measurements"`
	DeletedMeasurementIDs []string            `json:"deleted_measurement_ids"`
	UpsertedDiaryEntries  []GrowthDiaryEntry  `json:"upserted_diary_entries"`
	DeletedDiaryEntryIDs  []string            `json:"deleted_diary_entry_ids"`
}

// BabyAlbumItem represents an M3 baby album photo or video.
type BabyAlbumItem struct {
	ID                 string    `json:"id"`
	BabyID             string    `json:"baby_id"`
	UploaderID         string    `json:"uploader_id"`
	UploaderName       string    `json:"uploader_name"`
	StorageObjectID    string    `json:"storage_object_id"`
	Bucket             string    `json:"-"`
	ObjectKey          string    `json:"-"`
	MediaType          string    `json:"media_type"`
	ContentType        string    `json:"content_type"`
	SizeBytes          int64     `json:"size_bytes"`
	URL                string    `json:"url"`
	ThumbURL           *string   `json:"thumb_url"`
	ThumbStatus        string    `json:"thumb_status"`
	TakenAt            time.Time `json:"taken_at"`
	TakenOffsetMinutes *int      `json:"taken_offset_minutes"`
	TakenMonth         string    `json:"taken_month"`
	AgeLabelAtTaken    string    `json:"age_label_at_taken"`
	TakenLatitude      *float64  `json:"taken_latitude"`
	TakenLongitude     *float64  `json:"taken_longitude"`
	LocationCity       *string   `json:"location_city"`
	LocationDistrict   *string   `json:"location_district"`
	LocationSource     string    `json:"location_source"`
	MetadataSource     string    `json:"metadata_source"`
	ContentHash        *string   `json:"content_hash"`
	Title              *string   `json:"title"`
	Description        *string   `json:"description"`
	Message            *string   `json:"message"`
	Caption            *string   `json:"caption"`
	Tags               []string  `json:"tags"`
	Width              *int      `json:"width"`
	Height             *int      `json:"height"`
	DurationSec        *int      `json:"duration_sec"`
	IsFavorite         bool      `json:"is_favorite"`
	MilestoneLinked    bool      `json:"milestone_linked"`
	Version            int64     `json:"version"`
	IsDeleted          bool      `json:"is_deleted"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// CreateAlbumItemRequest represents POST /babies/{babyId}/album.
type CreateAlbumItemRequest struct {
	ID                 string    `json:"id"`
	StorageObjectID    string    `json:"storage_object_id"`
	MediaType          string    `json:"media_type"`
	TakenAt            time.Time `json:"taken_at"`
	TakenOffsetMinutes *int      `json:"taken_offset_minutes"`
	TakenLatitude      *float64  `json:"taken_latitude"`
	TakenLongitude     *float64  `json:"taken_longitude"`
	LocationCity       *string   `json:"location_city"`
	LocationDistrict   *string   `json:"location_district"`
	LocationSource     string    `json:"location_source"`
	MetadataSource     string    `json:"metadata_source"`
	ContentHash        *string   `json:"-"`
	Title              *string   `json:"title"`
	Description        *string   `json:"description"`
	Message            *string   `json:"message"`
	Caption            *string   `json:"caption"`
	Tags               []string  `json:"tags"`
	Width              *int      `json:"width"`
	Height             *int      `json:"height"`
	DurationSec        *int      `json:"duration_sec"`
	IsFavorite         bool      `json:"is_favorite"`
}

// UpdateAlbumItemRequest represents PATCH /babies/{babyId}/album/{itemId}.
type UpdateAlbumItemRequest struct {
	TakenAt               *time.Time `json:"taken_at"`
	TakenOffsetMinutes    *int       `json:"taken_offset_minutes"`
	LocationCity          *string    `json:"location_city"`
	LocationDistrict      *string    `json:"location_district"`
	LocationSource        string     `json:"location_source"`
	MetadataSource        string     `json:"metadata_source"`
	Title                 *string    `json:"title"`
	Description           *string    `json:"description"`
	Message               *string    `json:"message"`
	Caption               *string    `json:"caption"`
	Tags                  *[]string  `json:"tags"`
	IsFavorite            *bool      `json:"is_favorite"`
	ClearTakenOffset      bool       `json:"-"`
	ClearLocationCity     bool       `json:"-"`
	ClearLocationDistrict bool       `json:"-"`
	ClearTitle            bool       `json:"-"`
	ClearDescription      bool       `json:"-"`
	ClearMessage          bool       `json:"-"`
}

// BatchDeleteAlbumItemsRequest represents POST /babies/{babyId}/album/batch-delete.
type BatchDeleteAlbumItemsRequest struct {
	ItemIDs []string `json:"item_ids"`
}

// BatchDeleteAlbumItemsResponse is returned by POST /babies/{babyId}/album/batch-delete.
type BatchDeleteAlbumItemsResponse struct {
	DeletedCount int      `json:"deleted_count"`
	DeletedIDs   []string `json:"deleted_ids"`
	Message      string   `json:"message"`
}

// BatchMediaURLsRequest represents POST /babies/{babyId}/media-urls.
type BatchMediaURLsRequest struct {
	StorageObjectIDs []string `json:"storage_object_ids"`
}

// BatchMediaURLItem is one resolved presigned media URL.
type BatchMediaURLItem struct {
	StorageObjectID  string  `json:"storage_object_id"`
	URL              string  `json:"url"`
	ThumbURL         *string `json:"thumb_url"`
	ThumbStatus      string  `json:"thumb_status"`
	ExpiresInSeconds int     `json:"expires_in_seconds"`
}

// BatchMediaURLsResponse is returned by POST /babies/{babyId}/media-urls.
type BatchMediaURLsResponse struct {
	Items []BatchMediaURLItem `json:"items"`
}

// AlbumSyncResponse is returned by GET /babies/{babyId}/album/sync.
type AlbumSyncResponse struct {
	ServerTime     time.Time       `json:"server_time"`
	NextSince      time.Time       `json:"next_since"`
	NextSinceID    string          `json:"next_since_id"`
	HasMore        bool            `json:"has_more"`
	UpsertedItems  []BabyAlbumItem `json:"upserted_items"`
	DeletedItemIDs []string        `json:"deleted_item_ids"`
}

// AdminVoiceStatsResponse is returned by GET/PATCH /admin/voice/stats & settings.
type AdminVoiceStatsResponse struct {
	Enabled             bool `json:"enabled"`
	DailyQuotaPerFamily int  `json:"daily_quota_per_family"`
	Total24h            int  `json:"total_24h"`
	Saved24h            int  `json:"saved_24h"`
	NeedsConfirmation24 int  `json:"needs_confirmation_24h"`
	Failed24h           int  `json:"failed_24h"`
	AvgLatencyMs        int  `json:"avg_latency_ms"`
}
