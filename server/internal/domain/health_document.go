package domain

import "time"

// HealthDocument is one archived medical document (a visit, a lab report, a
// vaccine book) with ordered image or PDF attachments.
type HealthDocument struct {
	ID           string               `json:"id"`
	BabyID       string               `json:"baby_id"`
	CreatorID    string               `json:"creator_id"`
	CreatorName  string               `json:"creator_name"`
	UpdatedByID  *string              `json:"updated_by_id"`
	DocType      string               `json:"doc_type"`
	Title        string               `json:"title"`
	Organization *string              `json:"organization"`
	DocumentDate string               `json:"document_date"`
	Note         *string              `json:"note"`
	Files        []HealthDocumentFile `json:"files"`
	Version      int64                `json:"version"`
	IsDeleted    bool                 `json:"is_deleted"`
	UpdatedAt    time.Time            `json:"updated_at"`
}

// HealthDocumentFile is one attachment of a health document.
type HealthDocumentFile struct {
	StorageObjectID string  `json:"storage_object_id"`
	ContentType     string  `json:"content_type"`
	SizeBytes       int64   `json:"size_bytes"`
	URL             string  `json:"url"`
	ThumbURL        *string `json:"thumb_url"`
	ThumbStatus     string  `json:"thumb_status"`
	MediaKind       string  `json:"media_kind"`
	SortOrder       int     `json:"sort_order"`

	Bucket    string `json:"-"`
	ObjectKey string `json:"-"`
}

// HealthDocumentListResponse is returned by GET /babies/{babyId}/health-documents.
type HealthDocumentListResponse struct {
	Items      []HealthDocument `json:"items"`
	NextCursor *string          `json:"next_cursor"`
}

// HealthDocumentSyncResponse is returned by GET /babies/{babyId}/health-documents/sync.
type HealthDocumentSyncResponse struct {
	ServerTime         time.Time        `json:"server_time"`
	NextSince          time.Time        `json:"next_since"`
	NextSinceID        string           `json:"next_since_id"`
	HasMore            bool             `json:"has_more"`
	UpsertedDocuments  []HealthDocument `json:"upserted_documents"`
	DeletedDocumentIDs []string         `json:"deleted_document_ids"`
}

// CreateHealthDocumentRequest represents POST /babies/{babyId}/health-documents.
type CreateHealthDocumentRequest struct {
	ID            string   `json:"id"`
	DocType       string   `json:"doc_type"`
	Title         string   `json:"title"`
	Organization  *string  `json:"organization"`
	DocumentDate  string   `json:"document_date"`
	Note          *string  `json:"note"`
	FileObjectIDs []string `json:"file_object_ids"`
}

// UpdateHealthDocumentRequest represents PATCH /babies/{babyId}/health-documents/{documentId}.
type UpdateHealthDocumentRequest struct {
	DocType           *string   `json:"doc_type"`
	Title             *string   `json:"title"`
	Organization      *string   `json:"organization"`
	DocumentDate      *string   `json:"document_date"`
	Note              *string   `json:"note"`
	FileObjectIDs     *[]string `json:"file_object_ids"`
	ClearOrganization bool      `json:"-"`
	ClearNote         bool      `json:"-"`
}

// HealthDocumentUploadURLRequest is the upload-url body for health archives.
type HealthDocumentUploadURLRequest struct {
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
}

// HealthReportDocumentItem is the metadata-only archive index appended to a
// health report.
type HealthReportDocumentItem struct {
	ID           string  `json:"id"`
	DocType      string  `json:"doc_type"`
	Title        string  `json:"title"`
	Organization *string `json:"organization"`
	DocumentDate string  `json:"document_date"`
	FileCount    int     `json:"file_count"`
}
