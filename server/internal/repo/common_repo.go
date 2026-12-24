package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// DBTX abstracts *pgxpool.Pool and pgx.Tx.
type DBTX interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// AuditEntry carries parameters for appending an immutable audit_logs row.
type AuditEntry struct {
	ActorType   string
	ActorID     *string
	ActorLabel  string
	Module      string
	TargetType  string
	TargetID    string
	TargetLabel string
	Action      string
	RiskLevel   string
	Reason      *string
	Metadata    map[string]any
	IPAddress   string
}

// InsertAuditLog inserts an append-only record into audit_logs.
func InsertAuditLog(ctx context.Context, db DBTX, entry AuditEntry) error {
	metaBytes := []byte("{}")
	if len(entry.Metadata) > 0 {
		if b, err := json.Marshal(entry.Metadata); err == nil {
			metaBytes = b
		}
	}
	var actorUUID any
	if entry.ActorID != nil && strings.TrimSpace(*entry.ActorID) != "" {
		actorUUID = *entry.ActorID
	}
	var ipVal any
	if addr := parseClientIP(entry.IPAddress); addr != nil {
		ipVal = addr.String()
	}
	var targetType, targetID any
	if entry.TargetType != "" {
		targetType = entry.TargetType
	}
	if entry.TargetID != "" {
		targetID = entry.TargetID
	}
	_, err := db.Exec(ctx, `
		INSERT INTO audit_logs (
			actor_type, actor_id, actor_label, module, target_type, target_id,
			target_label, action, risk_level, reason, metadata, ip_address
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::jsonb, $12::inet)
	`, entry.ActorType, actorUUID, truncateRunes(entry.ActorLabel, 60), entry.Module,
		targetType, targetID, truncateRunes(entry.TargetLabel, 120),
		truncateRunes(entry.Action, 120), entry.RiskLevel, entry.Reason, string(metaBytes), ipVal)
	return err
}

func parseClientIP(raw string) *netip.Addr {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if i := strings.IndexByte(s, ','); i > 0 {
		s = strings.TrimSpace(s[:i])
	}
	if ap, err := netip.ParseAddrPort(s); err == nil {
		a := ap.Addr()
		return &a
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return &a
	}
	return nil
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func scanMemberSummary(row pgx.Row, now time.Time) (domain.MemberSummary, error) {
	var m domain.MemberSummary
	err := row.Scan(
		&m.ID, &m.Username, &m.Role, &m.IsActive, &m.Tone,
		&m.LastActiveAt, &m.Version, &m.UpdatedAt,
	)
	if err != nil {
		return m, err
	}
	m.StatusLabel = domain.MemberStatusLabel(m.IsActive, m.LastActiveAt, now)
	return m, nil
}

const babySelectCols = `
	b.id, b.family_id, b.nickname, b.full_name, b.avatar_url, b.gender, b.birthday,
	b.expected_birthday, b.blood_type, b.allergies, b.birth_weight_kg, b.birth_length_cm,
	b.feeding_mode, b.note, b.is_default, b.is_archived, b.display_order, b.version, b.updated_at,
	COALESCE(so.bucket, ''), COALESCE(so.object_key, ''), COALESCE(so.id::text, '')
`

func scanBabyProfile(row pgx.Row, now time.Time) (domain.BabyProfile, error) {
	var b domain.BabyProfile
	var birthday time.Time
	var expected *time.Time
	err := row.Scan(
		&b.ID, &b.FamilyID, &b.Nickname, &b.FullName, &b.AvatarURL,
		&b.Gender, &birthday, &expected, &b.BloodType, &b.Allergies,
		&b.BirthWeightKg, &b.BirthLengthCm, &b.FeedingMode, &b.Note,
		&b.IsDefault, &b.IsArchived, &b.DisplayOrder,
		&b.Version, &b.UpdatedAt, &b.AvatarBucket, &b.AvatarObjectKey, &b.AvatarStorageObjectID,
	)
	if err != nil {
		return b, err
	}
	b.Birthday = birthday.Format("2006-01-02")
	if expected != nil {
		s := expected.Format("2006-01-02")
		b.ExpectedBirthday = &s
	}
	b.AgeMonths, b.AgeLabel = domain.CalcBabyAge(birthday, now)
	return b, nil
}

func getActiveStorageLimits(ctx context.Context, db DBTX) (maxFileMB int, signedTTLMinutes int) {
	maxFileMB = 5
	signedTTLMinutes = 15
	_ = db.QueryRow(ctx, `
		SELECT max_file_mb, signed_url_ttl_minutes
		FROM storage_configs
		WHERE is_active = TRUE
		LIMIT 1
	`).Scan(&maxFileMB, &signedTTLMinutes)
	if maxFileMB < 1 {
		maxFileMB = 5
	}
	if signedTTLMinutes < 1 {
		signedTTLMinutes = 15
	}
	return maxFileMB, signedTTLMinutes
}

func scanCareRecord(row pgx.Row) (domain.CareRecord, error) {
	var rec domain.CareRecord
	var payloadBytes []byte
	var tags []string
	err := row.Scan(
		&rec.ID, &rec.BabyID, &rec.CreatorID, &rec.CreatorName, &rec.CreatorIsActive,
		&rec.EndedByID, &rec.EndedByName, &rec.UpdatedByID,
		&rec.Category, &rec.SubType, &rec.StartTime, &rec.EndTime, &rec.Status,
		&payloadBytes, &rec.DetailSchemaVersion, &rec.Note, &tags,
		&rec.IsBackfill, &rec.Source, &rec.IsDeleted, &rec.Version, &rec.UpdatedAt,
	)
	if err != nil {
		return rec, err
	}
	rec.DetailPayload = map[string]any{}
	if len(payloadBytes) > 0 {
		_ = json.Unmarshal(payloadBytes, &rec.DetailPayload)
	}
	if tags == nil {
		rec.Tags = []string{}
	} else {
		rec.Tags = tags
	}
	rec.Photos = []domain.MediaAttachment{}
	return rec, nil
}

func insertStorageObject(ctx context.Context, db DBTX, familyID, memberID, bucket, storageBackend, objectKey, purpose, contentType string, sizeBytes int64, refType string, refID *string) (string, error) {
	var id string
	err := db.QueryRow(ctx, `
		INSERT INTO storage_objects (
			family_id, object_key, bucket, purpose, content_type, size_bytes,
			ref_entity_type, ref_entity_id, status, uploaded_by_member_id, storage_backend, archive_month
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'active', $9, $10, $11)
		RETURNING id
	`, familyID, objectKey, bucket, purpose, contentType, sizeBytes, refType, refID, memberID, storageBackend, domain.ArchiveMonthOf(time.Now())).Scan(&id)
	return id, err
}

func getStorageObjectMetaByID(ctx context.Context, db DBTX, objectID string) (StorageObjectMeta, error) {
	var m StorageObjectMeta
	err := db.QueryRow(ctx, `
		SELECT id, COALESCE(family_id::text, ''), bucket, object_key, purpose, status, content_type, size_bytes,
		       COALESCE(thumb_status, 'none'), ref_entity_type, ref_entity_id::text
		FROM storage_objects
		WHERE id = $1
	`, objectID).Scan(&m.ID, &m.FamilyID, &m.Bucket, &m.ObjectKey, &m.Purpose, &m.Status, &m.ContentType, &m.SizeBytes, &m.ThumbStatus, &m.RefEntityType, &m.RefEntityID)
	if IsInvalidTextRep(err) {
		return m, domain.ErrValidation("文件对象 ID 须为合法 UUID")
	}
	if IsNoRows(err) {
		return m, domain.ErrUnprocessable("文件对象元数据不存在")
	}
	return m, err
}

// getStorageObjectMetasByIDs loads metadata for several objects in one query.
// Callers must validate the IDs are UUIDs first.
func getStorageObjectMetasByIDs(ctx context.Context, db DBTX, objectIDs []string) (map[string]StorageObjectMeta, error) {
	out := make(map[string]StorageObjectMeta, len(objectIDs))
	if len(objectIDs) == 0 {
		return out, nil
	}
	rows, err := db.Query(ctx, `
		SELECT id, COALESCE(family_id::text, ''), bucket, object_key, purpose, status, content_type, size_bytes,
		       COALESCE(thumb_status, 'none'), ref_entity_type, ref_entity_id::text
		FROM storage_objects
		WHERE id = ANY($1::uuid[])
	`, objectIDs)
	if err != nil {
		if IsInvalidTextRep(err) {
			return out, domain.ErrValidation("文件对象 ID 须为合法 UUID")
		}
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var m StorageObjectMeta
		if err := rows.Scan(&m.ID, &m.FamilyID, &m.Bucket, &m.ObjectKey, &m.Purpose, &m.Status, &m.ContentType, &m.SizeBytes, &m.ThumbStatus, &m.RefEntityType, &m.RefEntityID); err != nil {
			return out, err
		}
		out[m.ID] = m
	}
	return out, rows.Err()
}

// GetPlatformPolicy loads the public/admin registration policy from platform_settings.
func GetPlatformPolicy(ctx context.Context, db DBTX) (domain.PublicRegistrationPolicy, error) {
	pol := domain.PublicRegistrationPolicy{
		OpenRegistration:  true,
		ClosedTip:         "当前仅限邀请注册，请联系客服获取邀请链接",
		KeepIssuedInvites: true,
		KeepJoinEntry:     true,
	}
	rows, err := db.Query(ctx, `
		SELECT key, value FROM platform_settings
		WHERE key IN (
			'registration.open',
			'registration.closed_tip',
			'registration.keep_issued_invites',
			'registration.keep_join_entry',
			'registration.email_verify_enabled',
			'registration.sms_verify_enabled'
		)
	`)
	if err != nil {
		return pol, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var raw []byte
		if err := rows.Scan(&k, &raw); err != nil {
			return pol, err
		}
		switch k {
		case domain.SettingRegistrationOpen:
			_ = json.Unmarshal(raw, &pol.OpenRegistration)
		case domain.SettingRegistrationClosedTip:
			_ = json.Unmarshal(raw, &pol.ClosedTip)
		case domain.SettingRegistrationKeepInvites:
			_ = json.Unmarshal(raw, &pol.KeepIssuedInvites)
		case domain.SettingRegistrationKeepJoinEntry:
			_ = json.Unmarshal(raw, &pol.KeepJoinEntry)
		case domain.SettingRegistrationEmailVerify:
			_ = json.Unmarshal(raw, &pol.EmailVerifyEnabled)
		case domain.SettingRegistrationSMSVerify:
			_ = json.Unmarshal(raw, &pol.SMSVerifyEnabled)
		}
	}
	return pol, rows.Err()
}

func upsertPlatformSetting(ctx context.Context, db DBTX, key string, val any, adminID *string) error {
	raw, err := json.Marshal(val)
	if err != nil {
		return fmt.Errorf("marshal setting %s: %w", key, err)
	}
	var aid any
	if adminID != nil && *adminID != "" {
		aid = *adminID
	}
	_, err = db.Exec(ctx, `
		INSERT INTO platform_settings (key, value, updated_by, updated_at)
		VALUES ($1, $2::jsonb, $3, clock_timestamp())
		ON CONFLICT (key) DO UPDATE
		SET value = EXCLUDED.value,
		    updated_by = EXCLUDED.updated_by,
		    updated_at = clock_timestamp()
	`, key, string(raw), aid)
	return err
}

// GetRegistrationRateLimit loads the configurable registration rate-limit policy.
func GetRegistrationRateLimit(ctx context.Context, db DBTX) (domain.RegistrationRateLimitPolicy, error) {
	pol := domain.RegistrationRateLimitPolicy{
		Enabled:     true,
		WindowHours: 24,
		MaxPerIP:    3,
		MaxPerEmail: 3,
	}
	var raw []byte
	err := db.QueryRow(ctx, `SELECT value FROM platform_settings WHERE key = $1`, domain.SettingRegistrationRateLimit).Scan(&raw)
	if IsNoRows(err) {
		return pol, nil
	}
	if err != nil {
		return pol, err
	}
	_ = json.Unmarshal(raw, &pol)
	if pol.WindowHours < 1 {
		pol.WindowHours = 24
	}
	if pol.MaxPerIP < 1 {
		pol.MaxPerIP = 3
	}
	if pol.MaxPerEmail < 1 {
		pol.MaxPerEmail = 3
	}
	return pol, nil
}
