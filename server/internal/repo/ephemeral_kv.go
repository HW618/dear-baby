package repo

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
)

// EphemeralStore is the pluggable cache/temporary-state contract. The zero
// dependency backend stores the same key space in the database table
// ephemeral_kv; Redis is the optional external backend. Services must not
// depend on either driver type.
type EphemeralStore interface {
	// Backend returns "none" or "redis".
	Backend() string
	Close()
	Ping(ctx context.Context) (int, error)
	IncrWithTTL(ctx context.Context, key string, ttl time.Duration) (int64, error)
	GetInt(ctx context.Context, key string) (int64, error)
	Del(ctx context.Context, keys ...string) error

	SetMemberTokenVersion(ctx context.Context, memberID string, ver int64, ttl time.Duration) error
	GetMemberTokenVersion(ctx context.Context, memberID string) (int64, bool, error)
	SetAdminTokenVersion(ctx context.Context, adminID string, ver int64, ttl time.Duration) error
	GetAdminTokenVersion(ctx context.Context, adminID string) (int64, bool, error)

	StoreOTP(ctx context.Context, purpose, channel, targetHash, code string, ttl, cooldown time.Duration) (bool, error)
	DeleteOTP(ctx context.Context, purpose, channel, targetHash string)
	VerifyAndConsumeOTP(ctx context.Context, purpose, channel, targetHash, code string) (bool, error)

	StoreCaptcha(ctx context.Context, id, code string, ttl time.Duration) error
	VerifyAndConsumeCaptcha(ctx context.Context, id, code string) (bool, error)

	StoreAdminSetupToken(ctx context.Context, tokenHash, adminID string, ttl time.Duration) error
	ConsumeAdminSetupToken(ctx context.Context, tokenHash string) (string, bool, error)
	StoreAdminSetupCurrent(ctx context.Context, adminID, tokenHash string, ttl time.Duration) error
	GetAdminSetupCurrent(ctx context.Context, adminID string) (string, bool, error)
	DeleteAdminSetupToken(ctx context.Context, tokenHash string) error
	ClearSafeCache(ctx context.Context) (int64, error)

	StoreQRSession(ctx context.Context, sessionID, payload string, ttl time.Duration) error
	GetQRSession(ctx context.Context, sessionID string) (string, bool, error)
	ConsumeQRSession(ctx context.Context, sessionID string) (string, bool, error)

	StoreWeChatBindTicket(ctx context.Context, ticket, payload string, ttl time.Duration) error
	ConsumeWeChatBindTicket(ctx context.Context, ticket string) (string, bool, error)
}

// EphemeralInspector exposes the admin cache inspection surface. Both backends
// implement it; admin pages use it to render prefix statistics and key metadata
// without ever reading values.
type EphemeralInspector interface {
	InspectInfo(ctx context.Context) (domain.AdminRedisInfoView, []domain.AdminRedisPrefixStat, error)
	ListKeysMeta(ctx context.Context, prefix, q string, limit int) (int, []domain.AdminRedisKeyItem, error)
	DeleteSafeKeys(ctx context.Context, keys []string, prefix string) (int64, error)
}

var (
	_ EphemeralStore     = (*Redis)(nil)
	_ EphemeralInspector = (*Redis)(nil)
	_ EphemeralStore     = (*EphemeralKV)(nil)
	_ EphemeralInspector = (*EphemeralKV)(nil)
)

// buildPrefixStats is the single source for admin cache prefix labels.
func buildPrefixStats(counts map[string]int64) []domain.AdminRedisPrefixStat {
	return []domain.AdminRedisPrefixStat{
		{Prefix: "rl:", Label: "频率限制 (rl:*)", Count: counts["rl:"], Protected: false},
		{Prefix: "otp:", Label: "验证码与冷却 (otp:*)", Count: counts["otp:"], Protected: false},
		{Prefix: "captcha:", Label: "图形验证码 (captcha:*)", Count: counts["captcha:"], Protected: false},
		{Prefix: "qr:", Label: "扫码登录会话 (qr:*)", Count: counts["qr:"], Protected: false},
		{Prefix: "wechat:", Label: "微信绑定票据 (wechat:*)", Count: counts["wechat:"], Protected: false},
		{Prefix: "cache:", Label: "查询缓存 (cache:*)", Count: counts["cache:"], Protected: false},
		{Prefix: "auth:", Label: "会话吊销与初始化 (受保护)", Count: counts["auth:"], Protected: true},
		{Prefix: "other", Label: "其他键", Count: counts["other"], Protected: false},
	}
}

// EphemeralKV stores temporary state in the current database. It is the
// cache=none backend and requires the ephemeral_kv table from migration 000015.
type EphemeralKV struct {
	db DBTX
}

// NewEphemeralKV creates the database-backed ephemeral store.
func NewEphemeralKV(pg *Postgres) *EphemeralKV {
	return &EphemeralKV{db: pg.Pool}
}

// Backend identifies the database ephemeral store.
func (k *EphemeralKV) Backend() string { return "none" }

// Close is a no-op: the database pool owns the connection.
func (k *EphemeralKV) Close() {}

// Ping checks the ephemeral table is reachable.
func (k *EphemeralKV) Ping(ctx context.Context) (int, error) {
	start := time.Now()
	var one int
	err := k.db.QueryRow(ctx, `SELECT 1 FROM ephemeral_kv LIMIT 1`).Scan(&one)
	if err != nil && !IsNoRows(err) {
		return int(time.Since(start).Milliseconds()), err
	}
	return int(time.Since(start).Milliseconds()), nil
}

func (k *EphemeralKV) set(ctx context.Context, key, value string, ttl time.Duration) error {
	_, err := k.db.Exec(ctx, `
		INSERT INTO ephemeral_kv (key, value, expires_at, updated_at)
		VALUES ($1, $2, $3, clock_timestamp())
		ON CONFLICT (key) DO UPDATE
		SET value = EXCLUDED.value, expires_at = EXCLUDED.expires_at, updated_at = clock_timestamp()
	`, key, value, time.Now().UTC().Add(ttl))
	return err
}

func (k *EphemeralKV) get(ctx context.Context, key string) (string, bool, error) {
	var value string
	err := k.db.QueryRow(ctx, `
		SELECT value FROM ephemeral_kv
		WHERE key = $1 AND expires_at > clock_timestamp()
	`, key).Scan(&value)
	if IsNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

func (k *EphemeralKV) getDel(ctx context.Context, key string) (string, bool, error) {
	var value string
	err := k.db.QueryRow(ctx, `
		DELETE FROM ephemeral_kv
		WHERE key = $1 AND expires_at > clock_timestamp()
		RETURNING value
	`, key).Scan(&value)
	if IsNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

func (k *EphemeralKV) setNX(ctx context.Context, key, value string, ttl time.Duration) (bool, error) {
	expiresAt := time.Now().UTC().Add(ttl)
	ct, err := k.db.Exec(ctx, `
		INSERT INTO ephemeral_kv (key, value, expires_at, updated_at)
		VALUES ($1, $2, $3, clock_timestamp())
		ON CONFLICT (key) DO NOTHING
	`, key, value, expiresAt)
	if err != nil {
		return false, err
	}
	if ct.RowsAffected() > 0 {
		return true, nil
	}
	// The slot exists. It only becomes claimable once its window has expired.
	var claimed bool
	err = k.db.QueryRow(ctx, `
		UPDATE ephemeral_kv
		SET value = $2, expires_at = $3, updated_at = clock_timestamp()
		WHERE key = $1 AND expires_at <= clock_timestamp()
		RETURNING TRUE
	`, key, value, expiresAt).Scan(&claimed)
	if IsNoRows(err) {
		return false, nil
	}
	return claimed, err
}

// IncrWithTTL increments a counter, starting the window only on creation or
// after the previous window expired.
func (k *EphemeralKV) IncrWithTTL(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	var count int64
	now := time.Now().UTC()
	expiresAt := now.Add(ttl)
	err := k.db.QueryRow(ctx, `
		INSERT INTO ephemeral_kv (key, value, expires_at, updated_at)
		VALUES ($1, '1', $2, clock_timestamp())
		ON CONFLICT (key) DO UPDATE
		SET value = CASE
				WHEN ephemeral_kv.expires_at <= $3 THEN '1'
				ELSE (CAST(ephemeral_kv.value AS BIGINT) + 1)::text
			END,
			expires_at = CASE
				WHEN ephemeral_kv.expires_at <= $3 THEN $2
				ELSE ephemeral_kv.expires_at
			END,
			updated_at = clock_timestamp()
		RETURNING CAST(value AS INTEGER)
	`, key, expiresAt, now).Scan(&count)
	return count, err
}

// GetInt returns the integer stored at key (0 when missing or expired).
func (k *EphemeralKV) GetInt(ctx context.Context, key string) (int64, error) {
	val, ok, err := k.get(ctx, key)
	if err != nil || !ok {
		return 0, err
	}
	n, err := strconv.ParseInt(val, 10, 64)
	if err != nil {
		return 0, err
	}
	return n, nil
}

// Del deletes explicit keys.
func (k *EphemeralKV) Del(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	placeholders := make([]string, len(keys))
	args := make([]any, len(keys))
	for i, key := range keys {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = key
	}
	_, err := k.db.Exec(ctx, `DELETE FROM ephemeral_kv WHERE key IN (`+strings.Join(placeholders, ",")+`)`, args...)
	return err
}

func (k *EphemeralKV) SetMemberTokenVersion(ctx context.Context, memberID string, ver int64, ttl time.Duration) error {
	return k.set(ctx, "auth:member_ver:"+memberID, strconv.FormatInt(ver, 10), ttl)
}

func (k *EphemeralKV) GetMemberTokenVersion(ctx context.Context, memberID string) (int64, bool, error) {
	val, ok, err := k.get(ctx, "auth:member_ver:"+memberID)
	if err != nil || !ok {
		return 0, false, err
	}
	n, parseErr := strconv.ParseInt(val, 10, 64)
	return n, parseErr == nil, parseErr
}

func (k *EphemeralKV) SetAdminTokenVersion(ctx context.Context, adminID string, ver int64, ttl time.Duration) error {
	return k.set(ctx, "auth:admin_ver:"+adminID, strconv.FormatInt(ver, 10), ttl)
}

func (k *EphemeralKV) GetAdminTokenVersion(ctx context.Context, adminID string) (int64, bool, error) {
	val, ok, err := k.get(ctx, "auth:admin_ver:"+adminID)
	if err != nil || !ok {
		return 0, false, err
	}
	n, parseErr := strconv.ParseInt(val, 10, 64)
	return n, parseErr == nil, parseErr
}

func (k *EphemeralKV) StoreOTP(ctx context.Context, purpose, channel, targetHash, code string, ttl, cooldown time.Duration) (bool, error) {
	ok, err := k.setNX(ctx, fmt.Sprintf("otp:cd:%s:%s:%s", purpose, channel, targetHash), "1", cooldown)
	if err != nil || !ok {
		return false, err
	}
	if err := k.set(ctx, fmt.Sprintf("otp:%s:%s:%s", purpose, channel, targetHash), code, ttl); err != nil {
		return false, err
	}
	return true, nil
}

func (k *EphemeralKV) DeleteOTP(ctx context.Context, purpose, channel, targetHash string) {
	_ = k.Del(ctx,
		fmt.Sprintf("otp:cd:%s:%s:%s", purpose, channel, targetHash),
		fmt.Sprintf("otp:%s:%s:%s", purpose, channel, targetHash),
	)
}

func (k *EphemeralKV) VerifyAndConsumeOTP(ctx context.Context, purpose, channel, targetHash, code string) (bool, error) {
	val, ok, err := k.get(ctx, fmt.Sprintf("otp:%s:%s:%s", purpose, channel, targetHash))
	if err != nil || !ok {
		return false, err
	}
	if strings.TrimSpace(val) != strings.TrimSpace(code) {
		return false, nil
	}
	_ = k.Del(ctx, fmt.Sprintf("otp:%s:%s:%s", purpose, channel, targetHash))
	return true, nil
}

func (k *EphemeralKV) StoreCaptcha(ctx context.Context, id, code string, ttl time.Duration) error {
	return k.set(ctx, "captcha:"+id, strings.ToUpper(code), ttl)
}

func (k *EphemeralKV) VerifyAndConsumeCaptcha(ctx context.Context, id, code string) (bool, error) {
	if strings.TrimSpace(id) == "" || strings.TrimSpace(code) == "" {
		return false, nil
	}
	val, ok, err := k.getDel(ctx, "captcha:"+id)
	if err != nil || !ok {
		return false, err
	}
	return strings.EqualFold(strings.TrimSpace(val), strings.TrimSpace(code)), nil
}

func (k *EphemeralKV) StoreAdminSetupToken(ctx context.Context, tokenHash, adminID string, ttl time.Duration) error {
	return k.set(ctx, "admin:setup:"+tokenHash, adminID, ttl)
}

func (k *EphemeralKV) ConsumeAdminSetupToken(ctx context.Context, tokenHash string) (string, bool, error) {
	adminID, ok, err := k.getDel(ctx, "admin:setup:"+tokenHash)
	if err != nil || !ok {
		return "", false, err
	}
	_ = k.Del(ctx, "admin:setup:current:"+adminID)
	return adminID, true, nil
}

func (k *EphemeralKV) StoreAdminSetupCurrent(ctx context.Context, adminID, tokenHash string, ttl time.Duration) error {
	return k.set(ctx, "admin:setup:current:"+adminID, tokenHash, ttl)
}

func (k *EphemeralKV) GetAdminSetupCurrent(ctx context.Context, adminID string) (string, bool, error) {
	return k.get(ctx, "admin:setup:current:"+adminID)
}

func (k *EphemeralKV) DeleteAdminSetupToken(ctx context.Context, tokenHash string) error {
	return k.Del(ctx, "admin:setup:"+tokenHash)
}

// ClearSafeCache deletes only rate-limit, captcha and query cache keys.
func (k *EphemeralKV) ClearSafeCache(ctx context.Context) (int64, error) {
	ct, err := k.db.Exec(ctx, `
		DELETE FROM ephemeral_kv
		WHERE key LIKE 'rl:%' OR key LIKE 'captcha:%' OR key LIKE 'cache:%'
	`)
	if err != nil {
		return 0, err
	}
	return ct.RowsAffected(), nil
}

func (k *EphemeralKV) StoreQRSession(ctx context.Context, sessionID, payload string, ttl time.Duration) error {
	return k.set(ctx, "qr:sess:"+sessionID, payload, ttl)
}

func (k *EphemeralKV) GetQRSession(ctx context.Context, sessionID string) (string, bool, error) {
	return k.get(ctx, "qr:sess:"+sessionID)
}

func (k *EphemeralKV) ConsumeQRSession(ctx context.Context, sessionID string) (string, bool, error) {
	return k.getDel(ctx, "qr:sess:"+sessionID)
}

func (k *EphemeralKV) StoreWeChatBindTicket(ctx context.Context, ticket, payload string, ttl time.Duration) error {
	return k.set(ctx, "wechat:bind:"+ticket, payload, ttl)
}

func (k *EphemeralKV) ConsumeWeChatBindTicket(ctx context.Context, ticket string) (string, bool, error) {
	return k.getDel(ctx, "wechat:bind:"+ticket)
}

// KVStats reports live and expired-pending row counts for the admin cache page.
func (k *EphemeralKV) KVStats(ctx context.Context) (active, expired int64, err error) {
	err = k.db.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE expires_at > clock_timestamp()),
		       count(*) FILTER (WHERE expires_at <= clock_timestamp())
		FROM ephemeral_kv
	`).Scan(&active, &expired)
	return active, expired, err
}

// InspectInfo reports key counts per prefix for the admin cache page.
func (k *EphemeralKV) InspectInfo(ctx context.Context) (domain.AdminRedisInfoView, []domain.AdminRedisPrefixStat, error) {
	var info domain.AdminRedisInfoView
	info.Version = "ephemeral_kv"
	info.Mode = "database"
	info.Role = "primary"

	rows, err := k.db.Query(ctx, `
		SELECT key FROM ephemeral_kv WHERE expires_at > clock_timestamp()
	`)
	if err != nil {
		return info, nil, err
	}
	defer rows.Close()
	counts := map[string]int64{}
	var total int64
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return info, nil, err
		}
		total++
		classifyEphemeralKey(counts, key)
	}
	if err := rows.Err(); err != nil {
		return info, nil, err
	}
	info.TotalKeys = total
	return info, buildPrefixStats(counts), nil
}

// ListKeysMeta returns key metadata only (never values).
func (k *EphemeralKV) ListKeysMeta(ctx context.Context, prefix, q string, limit int) (int, []domain.AdminRedisKeyItem, error) {
	if limit < 1 || limit > 100 {
		limit = 50
	}
	q = strings.TrimSpace(strings.ToLower(q))
	where := []string{"expires_at > clock_timestamp()"}
	args := []any{}
	if prefix == "auth:" {
		where = append(where, "(key LIKE 'auth:%' OR key LIKE 'admin:setup:%')")
	} else if prefix != "" && prefix != "all" {
		args = append(args, prefix+"%")
		where = append(where, fmt.Sprintf("key LIKE $%d", len(args)))
	}
	if q != "" {
		args = append(args, "%"+q+"%")
		where = append(where, fmt.Sprintf("lower(key) LIKE $%d", len(args)))
	}
	args = append(args, limit)
	query := `SELECT key, expires_at FROM ephemeral_kv WHERE ` + strings.Join(where, " AND ") +
		fmt.Sprintf(" ORDER BY key LIMIT $%d", len(args))
	rows, err := k.db.Query(ctx, query, args...)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	items := make([]domain.AdminRedisKeyItem, 0, limit)
	for rows.Next() {
		var key string
		var expires time.Time
		if err := rows.Scan(&key, &expires); err != nil {
			return 0, nil, err
		}
		cat, deletable := ClassifyRedisKey(key)
		ttl := int64(time.Until(expires).Seconds())
		if ttl < 0 {
			ttl = 0
		}
		items = append(items, domain.AdminRedisKeyItem{
			Key:        key,
			Category:   cat,
			Type:       "string",
			TTLSeconds: ttl,
			Deletable:  deletable,
		})
	}
	return len(items), items, rows.Err()
}

// DeleteSafeKeys deletes explicit safe keys or a safe prefix; protected keys
// are never removed.
func (k *EphemeralKV) DeleteSafeKeys(ctx context.Context, keys []string, prefix string) (int64, error) {
	if len(keys) > 0 {
		for _, key := range keys {
			if IsProtectedRedisKey(key) {
				return 0, domain.ErrForbidden("禁止删除受保护的会话/初始化键: " + key)
			}
		}
		if err := k.Del(ctx, keys...); err != nil {
			return 0, err
		}
		return int64(len(keys)), nil
	}
	allowedPrefixes := map[string]bool{
		"rl:": true, "otp:": true, "captcha:": true,
		"qr:": true, "wechat:": true, "cache:": true,
	}
	if !allowedPrefixes[prefix] {
		return 0, domain.ErrForbidden("仅允许按安全前缀清理 (rl: / otp: / captcha: / qr: / wechat: / cache:)")
	}
	ct, err := k.db.Exec(ctx, `DELETE FROM ephemeral_kv WHERE key LIKE $1 AND key NOT LIKE 'auth:%' AND key NOT LIKE 'admin:setup:%'`, prefix+"%")
	if err != nil {
		return 0, err
	}
	return ct.RowsAffected(), nil
}

func classifyEphemeralKey(counts map[string]int64, key string) {
	for _, prefix := range []string{"rl:", "otp:", "captcha:", "qr:", "wechat:", "cache:", "auth:"} {
		if strings.HasPrefix(key, prefix) {
			counts[prefix]++
			return
		}
	}
	if strings.HasPrefix(key, "admin:setup:") {
		counts["auth:"]++
		return
	}
	counts["other"]++
}
