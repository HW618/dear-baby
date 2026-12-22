package repo

import (
	"context"
	"fmt"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

type FeedbackRepo struct {
	pg *Postgres
}

func NewFeedbackRepo(pg *Postgres) *FeedbackRepo {
	return &FeedbackRepo{pg: pg}
}

func (r *FeedbackRepo) ListFamilyFeedback(ctx context.Context, familyID string, page, pageSize int) (int, []domain.FeedbackTicket, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	var total int
	if err := r.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM feedback_tickets WHERE family_id = $1`, familyID).Scan(&total); err != nil {
		return 0, nil, err
	}

	rows, err := r.pg.Pool.Query(ctx, `
		SELECT id, ticket_no, category, content, status, created_at
		FROM feedback_tickets
		WHERE family_id = $1
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3
	`, familyID, pageSize, (page-1)*pageSize)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()

	tickets := make([]domain.FeedbackTicket, 0)
	ticketIdx := map[string]int{}
	var ids []string
	for rows.Next() {
		var t domain.FeedbackTicket
		if err := rows.Scan(&t.ID, &t.TicketNo, &t.Category, &t.Content, &t.Status, &t.CreatedAt); err != nil {
			return 0, nil, err
		}
		t.Replies = []domain.FeedbackReplyItem{}
		ticketIdx[t.ID] = len(tickets)
		ids = append(ids, t.ID)
		tickets = append(tickets, t)
	}
	if err := rows.Err(); err != nil {
		return 0, nil, err
	}

	if len(ids) > 0 {
		rRows, err := r.pg.Pool.Query(ctx, `
			SELECT id, ticket_id, author_label, content, created_at
			FROM feedback_replies
			WHERE ticket_id = ANY($1::uuid[])
			ORDER BY created_at ASC
		`, ids)
		if err != nil {
			return 0, nil, err
		}
		defer rRows.Close()
		for rRows.Next() {
			var rep domain.FeedbackReplyItem
			var tid string
			if err := rRows.Scan(&rep.ID, &tid, &rep.AuthorLabel, &rep.Content, &rep.CreatedAt); err != nil {
				return 0, nil, err
			}
			if idx, ok := ticketIdx[tid]; ok {
				tickets[idx].Replies = append(tickets[idx].Replies, rep)
			}
		}
	}

	return total, tickets, nil
}

func (r *FeedbackRepo) GetStorageLimits(ctx context.Context) (maxFileMB int, signedTTLMinutes int) {
	return getActiveStorageLimits(ctx, r.pg.Pool)
}

func (r *FeedbackRepo) GetStorageObjectByID(ctx context.Context, objectID string) (StorageObjectMeta, error) {
	var m StorageObjectMeta
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT id, COALESCE(family_id::text, ''), bucket, object_key, purpose, status, content_type, size_bytes
		FROM storage_objects
		WHERE id = $1
	`, objectID).Scan(&m.ID, &m.FamilyID, &m.Bucket, &m.ObjectKey, &m.Purpose, &m.Status, &m.ContentType, &m.SizeBytes)
	if IsNoRows(err) {
		return m, domain.ErrValidation("截图对象不存在")
	}
	return m, err
}

func (r *FeedbackRepo) CreateScreenshotObject(ctx context.Context, familyID, memberID, bucket, storageBackend, objectKey, contentType string, sizeBytes int64) (string, error) {
	var id string
	err := r.pg.Pool.QueryRow(ctx, `
		INSERT INTO storage_objects (
			family_id, object_key, bucket, purpose, content_type, size_bytes,
			ref_entity_type, status, uploaded_by_member_id, archive_month
		) VALUES ($1, $2, $3, 'feedback_screenshot', $4, $5, 'feedback_ticket', 'active', $6, $7)
		RETURNING id
	`, familyID, objectKey, bucket, contentType, sizeBytes, memberID, domain.ArchiveMonthOf(time.Now())).Scan(&id)
	return id, err
}

func (r *FeedbackRepo) CreateFeedbackTicket(ctx context.Context, familyID, memberID string, category, content string, contactName *string, screenshotObjectIDs []string, now time.Time) (domain.FeedbackTicket, error) {
	var t domain.FeedbackTicket
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return t, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var seq int64
	if seq, err = r.pg.NextSequence(ctx, tx, "feedback_ticket_no_seq"); err != nil {
		return t, err
	}
	ticketNo := fmt.Sprintf("FB-%d-%04d", now.Year(), seq)

	err = tx.QueryRow(ctx, `
		INSERT INTO feedback_tickets (ticket_no, family_id, member_id, contact_name, category, content)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, ticket_no, category, content, status, created_at
	`, ticketNo, familyID, memberID, contactName, category, content).Scan(
		&t.ID, &t.TicketNo, &t.Category, &t.Content, &t.Status, &t.CreatedAt,
	)
	if err != nil {
		return t, err
	}
	t.Replies = []domain.FeedbackReplyItem{}

	for idx, objID := range screenshotObjectIDs {
		var oFam, oPurp, oStatus string
		err := tx.QueryRow(ctx, `
			SELECT COALESCE(family_id::text, ''), purpose, status
			FROM storage_objects WHERE id = $1
		`, objID).Scan(&oFam, &oPurp, &oStatus)
		if IsNoRows(err) {
			return t, domain.ErrValidation("截图对象不存在")
		}
		if err != nil {
			return t, err
		}
		if oFam != familyID || oPurp != domain.StoragePurposeFeedbackScreenshot || oStatus != domain.StorageStatusActive {
			return t, domain.ErrForbidden("无权绑定该截图对象")
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO feedback_screenshots (ticket_id, storage_object_id, family_id, sort_order)
			VALUES ($1, $2, $3, $4)
		`, t.ID, objID, familyID, idx); err != nil {
			return t, err
		}
		_, _ = tx.Exec(ctx, `UPDATE storage_objects SET ref_entity_id = $1 WHERE id = $2`, t.ID, objID)
	}

	if err := tx.Commit(ctx); err != nil {
		return t, err
	}
	return t, nil
}
