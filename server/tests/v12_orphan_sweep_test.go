package tests

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A media upload that is never bound to a record (for example the user switches
// a health document from images to a PDF and abandons the earlier uploads) must
// become an orphan after the grace period, so the existing admin cleanup can
// reclaim it. Bound, fresh, non-media and already deleted rows must not change.
func TestV12_AbandonedMediaUploadsMarkedOrphan(t *testing.T) {
	h := setupHarness(t)
	tok, famID, _, babyID := h.registerTestFamily("v12-orphan-sweep")
	auth := map[string]string{"Authorization": "Bearer " + tok}
	ctx := context.Background()

	insert := func(purpose, status string, refID *string, age time.Duration) string {
		t.Helper()
		id := uuid.NewString()
		var deletedAt *time.Time
		if status == "deleted" {
			now := time.Now().UTC()
			deletedAt = &now
		}
		if _, err := h.pg.Pool.Exec(ctx, `
			INSERT INTO storage_objects (
				id, family_id, object_key, bucket, purpose, content_type,
				size_bytes, ref_entity_id, status, deleted_at, created_at)
			VALUES ($1, $2, $3, 'dear-baby-dev', $4, 'image/png', 1024, $5, $6, $7,
				clock_timestamp() - ($8::double precision * interval '1 second'))
		`, id, famID, "tests/orphan-sweep/"+id, purpose, refID, status, deletedAt, age.Seconds()); err != nil {
			t.Fatalf("insert storage object: %v", err)
		}
		return id
	}

	boundRef := uuid.NewString()
	abandonedHealth := insert("health_document", "active", nil, 48*time.Hour)
	abandonedDiary := insert("diary_photo", "active", nil, 48*time.Hour)
	freshUpload := insert("health_document", "active", nil, time.Minute)
	boundUpload := insert("health_document", "active", &boundRef, 48*time.Hour)
	nonMedia := insert("medical_export", "active", nil, 48*time.Hour)
	deletedRow := insert("health_document", "deleted", nil, 48*time.Hour)
	t.Cleanup(func() {
		_, _ = h.pg.Pool.Exec(ctx, `DELETE FROM storage_objects WHERE family_id = $1`, famID)
	})

	// Real surface: the health upload URL flow creates the object row before the
	// document exists. Abandoning the sheet must leave it reclaimable.
	pdfBody := []byte("%PDF-1.4\n% abandoned health upload\n")
	up := h.doReq("POST", "/api/v1/babies/"+babyID+"/health-documents/upload-url", map[string]any{
		"content_type": "application/pdf",
		"size_bytes":   len(pdfBody),
	}, auth)
	if up.Code != 200 {
		t.Fatalf("health upload-url failed: %d %s", up.Code, up.Body.String())
	}
	var uploaded struct {
		StorageObjectID string `json:"storage_object_id"`
		UploadURL       string `json:"upload_url"`
	}
	if err := json.Unmarshal(up.Body.Bytes(), &uploaded); err != nil {
		t.Fatalf("decode health upload-url: %v", err)
	}
	h.putSignedObject(uploaded.UploadURL, "application/pdf", pdfBody)
	if _, err := h.pg.Pool.Exec(ctx, `
		UPDATE storage_objects SET created_at = clock_timestamp() - interval '2 days' WHERE id = $1
	`, uploaded.StorageObjectID); err != nil {
		t.Fatalf("backdate health upload: %v", err)
	}

	h.cron.RunMaintenanceOnce(ctx)

	statusOf := func(id string) string {
		t.Helper()
		var status string
		if err := h.pg.Pool.QueryRow(ctx, `SELECT status FROM storage_objects WHERE id = $1`, id).Scan(&status); err != nil {
			t.Fatalf("read status for %s: %v", id, err)
		}
		return status
	}

	if got := statusOf(abandonedHealth); got != "orphan" {
		t.Fatalf("abandoned health upload = %q, want orphan", got)
	}
	if got := statusOf(abandonedDiary); got != "orphan" {
		t.Fatalf("abandoned diary upload = %q, want orphan", got)
	}
	if got := statusOf(uploaded.StorageObjectID); got != "orphan" {
		t.Fatalf("abandoned health upload object = %q, want orphan", got)
	}
	if got := statusOf(freshUpload); got != "active" {
		t.Fatalf("fresh upload = %q, want active", got)
	}
	if got := statusOf(boundUpload); got != "active" {
		t.Fatalf("bound upload = %q, want active", got)
	}
	if got := statusOf(nonMedia); got != "active" {
		t.Fatalf("non-media object = %q, want active", got)
	}
	if got := statusOf(deletedRow); got != "deleted" {
		t.Fatalf("deleted object = %q, want deleted", got)
	}
}
