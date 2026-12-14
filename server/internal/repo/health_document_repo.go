package repo

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

type HealthDocumentRepo struct {
	pg *Postgres
}

func NewHealthDocumentRepo(pg *Postgres) *HealthDocumentRepo {
	return &HealthDocumentRepo{pg: pg}
}

func (r *HealthDocumentRepo) GetStorageLimits(ctx context.Context) (maxFileMB int, signedTTLMinutes int) {
	return getActiveStorageLimits(ctx, r.pg.Pool)
}

func (r *HealthDocumentRepo) CreateStorageObject(ctx context.Context, familyID, memberID, bucket, storageBackend, objectKey, purpose, contentType string, sizeBytes int64, refType string, refID *string) (string, error) {
	return insertStorageObject(ctx, r.pg.Pool, familyID, memberID, bucket, storageBackend, objectKey, purpose, contentType, sizeBytes, refType, refID)
}

func (r *HealthDocumentRepo) GetStorageObjectByID(ctx context.Context, objectID string) (StorageObjectMeta, error) {
	return getStorageObjectMetaByID(ctx, r.pg.Pool, objectID)
}

func (r *HealthDocumentRepo) GetStorageObjectsByIDs(ctx context.Context, objectIDs []string) (map[string]StorageObjectMeta, error) {
	return getStorageObjectMetasByIDs(ctx, r.pg.Pool, objectIDs)
}

const healthDocSelectCols = `
	hd.id, hd.baby_id, hd.creator_id, m.username, hd.updated_by_id,
	hd.doc_type, hd.title, hd.organization, hd.document_date, hd.note,
	hd.version, hd.is_deleted, hd.updated_at
`

const healthDocFromJoins = `
	FROM health_documents hd
	JOIN members m ON m.id = hd.creator_id AND m.family_id = hd.family_id
`

func scanHealthDocument(row pgx.Row) (domain.HealthDocument, error) {
	var d domain.HealthDocument
	var documentDate time.Time
	err := row.Scan(
		&d.ID, &d.BabyID, &d.CreatorID, &d.CreatorName, &d.UpdatedByID,
		&d.DocType, &d.Title, &d.Organization, &documentDate, &d.Note,
		&d.Version, &d.IsDeleted, &d.UpdatedAt,
	)
	if err != nil {
		return d, err
	}
	d.DocumentDate = documentDate.Format("2006-01-02")
	d.Files = []domain.HealthDocumentFile{}
	return d, nil
}

func (r *HealthDocumentRepo) GetByID(ctx context.Context, familyID, babyID, documentID string) (domain.HealthDocument, error) {
	d, err := scanHealthDocument(r.pg.Pool.QueryRow(ctx, `
		SELECT `+healthDocSelectCols+healthDocFromJoins+`
		WHERE hd.id = $1 AND hd.family_id = $2 AND hd.baby_id = $3
	`, documentID, familyID, babyID))
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return d, domain.ErrNotFound("健康档案不存在")
	}
	if err != nil {
		return d, err
	}
	if !d.IsDeleted {
		files, err := r.loadFiles(ctx, familyID, []string{d.ID})
		if err != nil {
			return d, err
		}
		if list, ok := files[d.ID]; ok {
			d.Files = list
		}
	}
	return d, nil
}

func (r *HealthDocumentRepo) CheckConflictOrReplay(ctx context.Context, familyID, babyID, documentID string) (replay *domain.HealthDocument, conflict bool, err error) {
	var ownerFam, ownerBaby string
	err = r.pg.Pool.QueryRow(ctx, `SELECT family_id, baby_id FROM health_documents WHERE id = $1`, documentID).Scan(&ownerFam, &ownerBaby)
	if IsNoRows(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if ownerFam != familyID || ownerBaby != babyID {
		return nil, true, nil
	}
	d, err := r.GetByID(ctx, familyID, babyID, documentID)
	if err != nil {
		return nil, false, err
	}
	return &d, false, nil
}

func (r *HealthDocumentRepo) loadFiles(ctx context.Context, familyID string, documentIDs []string) (map[string][]domain.HealthDocumentFile, error) {
	out := make(map[string][]domain.HealthDocumentFile, len(documentIDs))
	if len(documentIDs) == 0 {
		return out, nil
	}
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT f.document_id, so.id, so.content_type, so.size_bytes, so.bucket, so.object_key, f.sort_order
		FROM health_document_files f
		JOIN storage_objects so ON so.id = f.storage_object_id AND so.family_id = f.family_id
		WHERE f.family_id = $1 AND f.document_id = ANY($2::uuid[]) AND so.status = 'active'
		ORDER BY f.document_id, f.sort_order ASC
	`, familyID, documentIDs)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var docID string
		var f domain.HealthDocumentFile
		if err := rows.Scan(&docID, &f.StorageObjectID, &f.ContentType, &f.SizeBytes, &f.Bucket, &f.ObjectKey, &f.SortOrder); err != nil {
			return out, err
		}
		f.MediaKind = mediaKindFor(f.ContentType)
		out[docID] = append(out[docID], f)
	}
	return out, rows.Err()
}

func mediaKindFor(contentType string) string {
	if strings.EqualFold(strings.TrimSpace(strings.Split(contentType, ";")[0]), "application/pdf") {
		return "pdf"
	}
	return "image"
}

func (r *HealthDocumentRepo) List(ctx context.Context, familyID, babyID, docType, query string, limit int, cursor string) ([]domain.HealthDocument, *string, error) {
	if limit < 1 || limit > 100 {
		limit = 30
	}
	conds := []string{"hd.family_id = $1", "hd.baby_id = $2", "hd.is_deleted = FALSE"}
	args := []any{familyID, babyID}
	if docType != "" && docType != "all" {
		args = append(args, docType)
		conds = append(conds, fmt.Sprintf("hd.doc_type = $%d", len(args)))
	}
	if q := strings.TrimSpace(query); q != "" {
		args = append(args, "%"+q+"%")
		conds = append(conds, fmt.Sprintf("(hd.title ILIKE $%d OR COALESCE(hd.organization,'') ILIKE $%d)", len(args), len(args)))
	}
	if cursor != "" {
		if raw, err := base64.RawURLEncoding.DecodeString(cursor); err == nil {
			parts := strings.SplitN(string(raw), "|", 2)
			if len(parts) == 2 {
				if d, err := time.Parse("2006-01-02", parts[0]); err == nil {
					args = append(args, d, parts[1])
					n := len(args)
					conds = append(conds, fmt.Sprintf("(hd.document_date, hd.id) < ($%d, $%d::uuid)", n-1, n))
				}
			}
		}
	}
	args = append(args, limit+1)
	rows, err := r.pg.Pool.Query(ctx, fmt.Sprintf(`
		SELECT %s %s
		WHERE %s
		ORDER BY hd.document_date DESC, hd.id DESC
		LIMIT $%d
	`, healthDocSelectCols, healthDocFromJoins, strings.Join(conds, " AND "), len(args)), args...)
	if err != nil {
		return nil, nil, err
	}
	docs := make([]domain.HealthDocument, 0)
	ids := make([]string, 0)
	for rows.Next() {
		d, err := scanHealthDocument(rows)
		if err != nil {
			rows.Close()
			return nil, nil, err
		}
		docs = append(docs, d)
		ids = append(ids, d.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	var nextCursor *string
	if len(docs) > limit {
		docs = docs[:limit]
		ids = ids[:limit]
		last := docs[limit-1]
		tok := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%s|%s", last.DocumentDate, last.ID)))
		nextCursor = &tok
	}
	files, err := r.loadFiles(ctx, familyID, ids)
	if err != nil {
		return nil, nil, err
	}
	for i := range docs {
		if list, ok := files[docs[i].ID]; ok {
			docs[i].Files = list
		}
	}
	return docs, nextCursor, nil
}

func (r *HealthDocumentRepo) Create(ctx context.Context, familyID, babyID, memberID string, req domain.CreateHealthDocumentRequest) (domain.HealthDocument, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return domain.HealthDocument{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(ctx, `
		INSERT INTO health_documents (
			id, family_id, baby_id, creator_id, updated_by_id,
			doc_type, title, organization, document_date, note,
			created_at, updated_at
		) VALUES ($1, $2, $3, $4, $4, $5, $6, $7, $8::date, $9, clock_timestamp(), clock_timestamp())
	`, req.ID, familyID, babyID, memberID, req.DocType, req.Title, req.Organization, req.DocumentDate, req.Note)
	if err != nil {
		if _, ok := IsUniqueViolation(err); ok {
			_ = tx.Rollback(ctx)
			existing, conflict, cErr := r.CheckConflictOrReplay(ctx, familyID, babyID, req.ID)
			if cErr != nil {
				return domain.HealthDocument{}, cErr
			}
			if conflict {
				return domain.HealthDocument{}, domain.ErrConflict(domain.ErrCodeRecordIDConflict, "记录 ID 冲突")
			}
			if existing != nil {
				return *existing, nil
			}
		}
		return domain.HealthDocument{}, mapHealthDocConstraint(err)
	}
	if err := bindHealthDocumentFilesTx(ctx, tx, familyID, req.ID, req.FileObjectIDs); err != nil {
		return domain.HealthDocument{}, err
	}
	_, _ = tx.Exec(ctx, `UPDATE families SET last_active_at = clock_timestamp() WHERE id = $1`, familyID)
	if err := tx.Commit(ctx); err != nil {
		return domain.HealthDocument{}, mapHealthDocConstraint(err)
	}
	return r.GetByID(ctx, familyID, babyID, req.ID)
}

func (r *HealthDocumentRepo) Update(ctx context.Context, familyID, babyID, documentID, editorID string, req domain.UpdateHealthDocumentRequest, expectedVersion *int64) (domain.HealthDocument, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return domain.HealthDocument{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var curVer int64
	var isDel bool
	err = tx.QueryRow(ctx, `
		SELECT version, is_deleted FROM health_documents
		WHERE id = $1 AND family_id = $2 AND baby_id = $3 FOR UPDATE
	`, documentID, familyID, babyID).Scan(&curVer, &isDel)
	if IsNoRows(err) || IsInvalidTextRep(err) || isDel {
		return domain.HealthDocument{}, domain.ErrNotFound("健康档案不存在")
	}
	if err != nil {
		return domain.HealthDocument{}, err
	}
	if expectedVersion != nil && curVer != *expectedVersion {
		return domain.HealthDocument{}, domain.ErrPrecondition("健康档案已被家庭成员修改，请刷新后重试")
	}

	_, err = tx.Exec(ctx, `
		UPDATE health_documents
		SET doc_type = COALESCE($4, doc_type),
		    title = COALESCE($5, title),
		    organization = CASE WHEN $6 THEN NULL ELSE COALESCE($7, organization) END,
		    document_date = COALESCE($8::date, document_date),
		    note = CASE WHEN $9 THEN NULL ELSE COALESCE($10, note) END,
		    updated_by_id = $11
		WHERE id = $1 AND family_id = $2 AND baby_id = $3
	`, documentID, familyID, babyID, req.DocType, req.Title,
		req.ClearOrganization, req.Organization, req.DocumentDate,
		req.ClearNote, req.Note, editorID)
	if err != nil {
		return domain.HealthDocument{}, mapHealthDocConstraint(err)
	}

	if req.FileObjectIDs != nil {
		prevRows, err := tx.Query(ctx, `
			SELECT storage_object_id FROM health_document_files
			WHERE document_id = $1 AND family_id = $2
		`, documentID, familyID)
		if err != nil {
			return domain.HealthDocument{}, err
		}
		var prevIDs []string
		for prevRows.Next() {
			var oid string
			if err := prevRows.Scan(&oid); err == nil {
				prevIDs = append(prevIDs, oid)
			}
		}
		prevRows.Close()
		if _, err := tx.Exec(ctx, `DELETE FROM health_document_files WHERE document_id = $1 AND family_id = $2`, documentID, familyID); err != nil {
			return domain.HealthDocument{}, err
		}
		if err := bindHealthDocumentFilesTx(ctx, tx, familyID, documentID, *req.FileObjectIDs); err != nil {
			return domain.HealthDocument{}, err
		}
		keep := make(map[string]struct{}, len(*req.FileObjectIDs))
		for _, id := range *req.FileObjectIDs {
			keep[id] = struct{}{}
		}
		for _, pid := range prevIDs {
			if _, ok := keep[pid]; !ok {
				_, _ = tx.Exec(ctx, `UPDATE storage_objects SET status = 'orphan' WHERE id = $1 AND family_id = $2 AND status = 'active'`, pid, familyID)
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.HealthDocument{}, mapHealthDocConstraint(err)
	}
	return r.GetByID(ctx, familyID, babyID, documentID)
}

func (r *HealthDocumentRepo) SoftDelete(ctx context.Context, familyID, babyID, documentID, memberID string) error {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	ct, err := tx.Exec(ctx, `
		UPDATE health_documents
		SET is_deleted = TRUE, deleted_at = clock_timestamp(), updated_by_id = $4
		WHERE id = $1 AND family_id = $2 AND baby_id = $3 AND is_deleted = FALSE
	`, documentID, familyID, babyID, memberID)
	if IsInvalidTextRep(err) {
		return domain.ErrNotFound("健康档案不存在")
	}
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound("健康档案不存在")
	}
	if _, err := tx.Exec(ctx, `
		UPDATE storage_objects SET status = 'orphan'
		WHERE family_id = $1 AND status = 'active'
		  AND id IN (SELECT storage_object_id FROM health_document_files WHERE document_id = $2 AND family_id = $1)
	`, familyID, documentID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM health_document_files WHERE document_id = $1 AND family_id = $2`, documentID, familyID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *HealthDocumentRepo) Sync(ctx context.Context, familyID, babyID string, since time.Time, sinceID string, limit int) (domain.HealthDocumentSyncResponse, error) {
	if limit < 1 || limit > 500 {
		limit = 200
	}
	var serverTime time.Time
	_ = r.pg.Pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&serverTime)

	rows, err := r.pg.Pool.Query(ctx, `
		SELECT `+healthDocSelectCols+healthDocFromJoins+`
		WHERE hd.family_id = $1 AND hd.baby_id = $2
		  AND (hd.updated_at > $3 OR (hd.updated_at = $3 AND hd.id > $4::uuid))
		ORDER BY hd.updated_at ASC, hd.id ASC
		LIMIT $5
	`, familyID, babyID, since, sinceID, limit+1)
	if err != nil {
		return domain.HealthDocumentSyncResponse{}, err
	}
	var all []domain.HealthDocument
	var ids []string
	for rows.Next() {
		d, err := scanHealthDocument(rows)
		if err != nil {
			rows.Close()
			return domain.HealthDocumentSyncResponse{}, err
		}
		all = append(all, d)
		if !d.IsDeleted {
			ids = append(ids, d.ID)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return domain.HealthDocumentSyncResponse{}, err
	}
	hasMore := false
	if len(all) > limit {
		hasMore = true
		all = all[:limit]
	}
	files, err := r.loadFiles(ctx, familyID, ids)
	if err != nil {
		return domain.HealthDocumentSyncResponse{}, err
	}
	res := domain.HealthDocumentSyncResponse{
		ServerTime:         serverTime,
		NextSince:          since,
		NextSinceID:        sinceID,
		HasMore:            hasMore,
		UpsertedDocuments:  []domain.HealthDocument{},
		DeletedDocumentIDs: []string{},
	}
	for _, d := range all {
		res.NextSince = d.UpdatedAt
		res.NextSinceID = d.ID
		if d.IsDeleted {
			res.DeletedDocumentIDs = append(res.DeletedDocumentIDs, d.ID)
			continue
		}
		if list, ok := files[d.ID]; ok {
			d.Files = list
		}
		res.UpsertedDocuments = append(res.UpsertedDocuments, d)
	}
	return res, nil
}

func (r *HealthDocumentRepo) ReportIndex(ctx context.Context, familyID, babyID, startDate, endDate string) ([]domain.HealthReportDocumentItem, error) {
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT hd.id, hd.doc_type, hd.title, hd.organization, hd.document_date,
		       (SELECT count(*) FROM health_document_files f WHERE f.document_id = hd.id AND f.family_id = hd.family_id)::int
		FROM health_documents hd
		WHERE hd.family_id = $1 AND hd.baby_id = $2 AND hd.is_deleted = FALSE
		  AND hd.document_date >= $3::date AND hd.document_date <= $4::date
		ORDER BY hd.document_date DESC, hd.id DESC
	`, familyID, babyID, startDate, endDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.HealthReportDocumentItem, 0)
	for rows.Next() {
		var it domain.HealthReportDocumentItem
		var d time.Time
		if err := rows.Scan(&it.ID, &it.DocType, &it.Title, &it.Organization, &d, &it.FileCount); err != nil {
			return nil, err
		}
		it.DocumentDate = d.Format("2006-01-02")
		out = append(out, it)
	}
	return out, rows.Err()
}

func bindHealthDocumentFilesTx(ctx context.Context, tx Tx, familyID, documentID string, objectIDs []string) error {
	for i, oid := range objectIDs {
		if _, err := tx.Exec(ctx, `
			INSERT INTO health_document_files (document_id, storage_object_id, family_id, sort_order)
			VALUES ($1, $2, $3, $4)
		`, documentID, oid, familyID, i); err != nil {
			return mapHealthDocConstraint(err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE storage_objects SET ref_entity_type = 'health_document', ref_entity_id = $1
			WHERE id = $2 AND family_id = $3
		`, documentID, oid, familyID); err != nil {
			return err
		}
	}
	return nil
}

func mapHealthDocConstraint(err error) error {
	if err == nil {
		return nil
	}
	if !IsCheckViolation(err) {
		if IsForeignKeyViolation(err) {
			return domain.ErrUnprocessable("健康档案附件无效或跨家庭引用")
		}
		return err
	}
	msg := err.Error()
	if strings.Contains(msg, "health document limit reached") {
		return domain.ErrConflict(domain.ErrCodeHealthArchiveLimit, "健康档案数量已达上限")
	}
	return domain.ErrUnprocessable("健康档案附件数量、类型或图片/PDF 组合不符合要求")
}
