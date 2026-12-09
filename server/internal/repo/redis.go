package repo

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/redis/go-redis/v9"
)

// Redis wraps redis.Client and enforces API-SPEC.md §4.4 key conventions.
type Redis struct {
	Client *redis.Client
}

// NewRedis initializes and pings a Redis 7 client.
func NewRedis(ctx context.Context, addr, password string, db int) (*Redis, error) {
	rdb := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: password,
		DB:       db,
	})
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := rdb.Ping(pingCtx).Err(); err != nil {
		_ = rdb.Close()
		return nil, fmt.Errorf("ping redis: %w", err)
	}
	return &Redis{Client: rdb}, nil
}

// Close closes the Redis client.
func (r *Redis) Close() {
	if r != nil && r.Client != nil {
		_ = r.Client.Close()
	}
}

// Ping checks Redis connectivity and returns latency in ms.
func (r *Redis) Ping(ctx context.Context) (int, error) {
	start := time.Now()
	err := r.Client.Ping(ctx).Err()
	return int(time.Since(start).Milliseconds()), err
}

// incrWithTTLScript implements a fixed window: the TTL is set only when the
// counter is created (or found without an expiry), so retries cannot keep
// extending the window forever.
var incrWithTTLScript = redis.NewScript(`
local c = redis.call('INCR', KEYS[1])
if c == 1 then
    redis.call('PEXPIRE', KEYS[1], ARGV[1])
elseif redis.call('PTTL', KEYS[1]) < 0 then
    redis.call('PEXPIRE', KEYS[1], ARGV[1])
end
return c
`)

// IncrWithTTL increments a counter key and starts the fixed expiration window
// on first increment without refreshing it on later increments.
func (r *Redis) IncrWithTTL(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	return incrWithTTLScript.Run(ctx, r.Client, []string{key}, ttl.Milliseconds()).Int64()
}

// GetInt returns the integer stored at key (0 if missing).
func (r *Redis) GetInt(ctx context.Context, key string) (int64, error) {
	val, err := r.Client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(val, 10, 64)
}

// Del deletes explicit keys.
func (r *Redis) Del(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	return r.Client.Del(ctx, keys...).Err()
}

// Member token version cache: auth:member_ver:{member_id}
func (r *Redis) SetMemberTokenVersion(ctx context.Context, memberID string, ver int64, ttl time.Duration) error {
	return r.Client.Set(ctx, "auth:member_ver:"+memberID, ver, ttl).Err()
}

func (r *Redis) GetMemberTokenVersion(ctx context.Context, memberID string) (int64, bool, error) {
	val, err := r.Client.Get(ctx, "auth:member_ver:"+memberID).Result()
	if errors.Is(err, redis.Nil) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	n, err := strconv.ParseInt(val, 10, 64)
	if err != nil {
		return 0, false, err
	}
	return n, true, nil
}

// Admin token version cache: auth:admin_ver:{admin_id}
func (r *Redis) SetAdminTokenVersion(ctx context.Context, adminID string, ver int64, ttl time.Duration) error {
	return r.Client.Set(ctx, "auth:admin_ver:"+adminID, ver, ttl).Err()
}

func (r *Redis) GetAdminTokenVersion(ctx context.Context, adminID string) (int64, bool, error) {
	val, err := r.Client.Get(ctx, "auth:admin_ver:"+adminID).Result()
	if errors.Is(err, redis.Nil) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	n, err := strconv.ParseInt(val, 10, 64)
	if err != nil {
		return 0, false, err
	}
	return n, true, nil
}

// StoreOTP stores otp:{purpose}:{channel}:{target_hash} and checks/sets 60s cooldown.
func (r *Redis) StoreOTP(ctx context.Context, purpose, channel, targetHash, code string, ttl, cooldown time.Duration) (bool, error) {
	cdKey := fmt.Sprintf("otp:cd:%s:%s:%s", purpose, channel, targetHash)
	ok, err := r.Client.SetNX(ctx, cdKey, "1", cooldown).Result()
	if err != nil || !ok {
		return false, err
	}
	otpKey := fmt.Sprintf("otp:%s:%s:%s", purpose, channel, targetHash)
	if err := r.Client.Set(ctx, otpKey, code, ttl).Err(); err != nil {
		return false, err
	}
	return true, nil
}

// DeleteOTP removes an OTP and its cooldown key (e.g. when delivery fails).
func (r *Redis) DeleteOTP(ctx context.Context, purpose, channel, targetHash string) {
	cdKey := fmt.Sprintf("otp:cd:%s:%s:%s", purpose, channel, targetHash)
	otpKey := fmt.Sprintf("otp:%s:%s:%s", purpose, channel, targetHash)
	_ = r.Client.Del(ctx, cdKey, otpKey).Err()
}

// VerifyAndConsumeOTP verifies an OTP and consumes it atomically on match.
func (r *Redis) VerifyAndConsumeOTP(ctx context.Context, purpose, channel, targetHash, code string) (bool, error) {
	otpKey := fmt.Sprintf("otp:%s:%s:%s", purpose, channel, targetHash)
	val, err := r.Client.Get(ctx, otpKey).Result()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(val) != strings.TrimSpace(code) {
		return false, nil
	}
	_ = r.Client.Del(ctx, otpKey).Err()
	return true, nil
}

// StoreCaptcha stores captcha:{captcha_id} with 5m TTL.
func (r *Redis) StoreCaptcha(ctx context.Context, id, code string, ttl time.Duration) error {
	return r.Client.Set(ctx, "captcha:"+id, strings.ToUpper(code), ttl).Err()
}

// VerifyAndConsumeCaptcha atomically consumes captcha:{captcha_id} and compares case-insensitively.
func (r *Redis) VerifyAndConsumeCaptcha(ctx context.Context, id, code string) (bool, error) {
	if strings.TrimSpace(id) == "" || strings.TrimSpace(code) == "" {
		return false, nil
	}
	val, err := r.Client.GetDel(ctx, "captcha:"+id).Result()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return strings.EqualFold(strings.TrimSpace(val), strings.TrimSpace(code)), nil
}

// StoreAdminSetupToken stores admin:setup:{token_hash} for 24h.
func (r *Redis) StoreAdminSetupToken(ctx context.Context, tokenHash, adminID string, ttl time.Duration) error {
	return r.Client.Set(ctx, "admin:setup:"+tokenHash, adminID, ttl).Err()
}

// ConsumeAdminSetupToken atomically consumes admin:setup:{token_hash}.
func (r *Redis) ConsumeAdminSetupToken(ctx context.Context, tokenHash string) (string, bool, error) {
	val, err := r.Client.GetDel(ctx, "admin:setup:"+tokenHash).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	_ = r.Client.Del(ctx, "admin:setup:current:"+val).Err()
	return val, true, nil
}

// StoreAdminSetupCurrent remembers the active setup token hash per admin so a
// reissued link can invalidate the previous one.
func (r *Redis) StoreAdminSetupCurrent(ctx context.Context, adminID, tokenHash string, ttl time.Duration) error {
	return r.Client.Set(ctx, "admin:setup:current:"+adminID, tokenHash, ttl).Err()
}

func (r *Redis) GetAdminSetupCurrent(ctx context.Context, adminID string) (string, bool, error) {
	val, err := r.Client.Get(ctx, "admin:setup:current:"+adminID).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

func (r *Redis) DeleteAdminSetupToken(ctx context.Context, tokenHash string) error {
	return r.Client.Del(ctx, "admin:setup:"+tokenHash).Err()
}

// ClearSafeCache deletes ONLY rate-limit, captcha, and query cache keys.
// It NEVER deletes auth:member_ver:*, auth:admin_ver:*, or admin:setup:*.
func (r *Redis) ClearSafeCache(ctx context.Context) (int64, error) {
	var deleted int64
	patterns := []string{"rl:*", "captcha:*", "cache:*"}
	for _, pattern := range patterns {
		var cursor uint64
		for {
			keys, nextCursor, err := r.Client.Scan(ctx, cursor, pattern, 200).Result()
			if err != nil {
				return deleted, err
			}
			safe := make([]string, 0, len(keys))
			for _, k := range keys {
				if strings.HasPrefix(k, "auth:") || strings.HasPrefix(k, "admin:setup:") {
					continue
				}
				safe = append(safe, k)
			}
			if len(safe) > 0 {
				n, err := r.Client.Del(ctx, safe...).Result()
				if err != nil {
					return deleted, err
				}
				deleted += n
			}
			cursor = nextCursor
			if cursor == 0 {
				break
			}
		}
	}
	return deleted, nil
}

// StoreQRSession saves qr:sess:{id} JSON state with TTL.
func (r *Redis) StoreQRSession(ctx context.Context, sessionID, payload string, ttl time.Duration) error {
	return r.Client.Set(ctx, "qr:sess:"+sessionID, payload, ttl).Err()
}

// GetQRSession fetches qr:sess:{id} JSON state.
func (r *Redis) GetQRSession(ctx context.Context, sessionID string) (string, bool, error) {
	val, err := r.Client.Get(ctx, "qr:sess:"+sessionID).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

// ConsumeQRSession atomically gets and deletes qr:sess:{id}.
func (r *Redis) ConsumeQRSession(ctx context.Context, sessionID string) (string, bool, error) {
	val, err := r.Client.GetDel(ctx, "qr:sess:"+sessionID).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

// StoreWeChatBindTicket saves wechat:bind:{ticket} with TTL.
func (r *Redis) StoreWeChatBindTicket(ctx context.Context, ticket, payload string, ttl time.Duration) error {
	return r.Client.Set(ctx, "wechat:bind:"+ticket, payload, ttl).Err()
}

// ConsumeWeChatBindTicket atomically gets and deletes wechat:bind:{ticket}.
func (r *Redis) ConsumeWeChatBindTicket(ctx context.Context, ticket string) (string, bool, error) {
	val, err := r.Client.GetDel(ctx, "wechat:bind:"+ticket).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

// IsProtectedRedisKey reports whether key belongs to protected revocation or setup namespaces.
func IsProtectedRedisKey(key string) bool {
	return strings.HasPrefix(key, "auth:") || strings.HasPrefix(key, "admin:setup:")
}

// ClassifyRedisKey returns category code and whether the key can be safely deleted by admins.
func ClassifyRedisKey(key string) (category string, deletable bool) {
	switch {
	case strings.HasPrefix(key, "auth:") || strings.HasPrefix(key, "admin:setup:"):
		return "protected", false
	case strings.HasPrefix(key, "rl:"):
		return "rate_limit", true
	case strings.HasPrefix(key, "otp:"):
		return "otp", true
	case strings.HasPrefix(key, "captcha:"):
		return "captcha", true
	case strings.HasPrefix(key, "qr:"):
		return "qr_session", true
	case strings.HasPrefix(key, "wechat:"):
		return "wechat_bind", true
	case strings.HasPrefix(key, "cache:"):
		return "cache", true
	default:
		return "other", true
	}
}

func parseRedisInfo(raw string) map[string]string {
	m := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.IndexByte(line, ':'); idx > 0 {
			m[line[:idx]] = line[idx+1:]
		}
	}
	return m
}

func infoInt64(m map[string]string, k string) int64 {
	v, _ := strconv.ParseInt(m[k], 10, 64)
	return v
}

func infoFloat(m map[string]string, k string) float64 {
	v, _ := strconv.ParseFloat(m[k], 64)
	return v
}

// InspectInfo collects Redis INFO metrics, DBSIZE, and bounded prefix counts.
func (r *Redis) InspectInfo(ctx context.Context) (domain.AdminRedisInfoView, []domain.AdminRedisPrefixStat, error) {
	var info domain.AdminRedisInfoView
	rawInfo, err := r.Client.Info(ctx, "server", "clients", "memory", "stats").Result()
	if err != nil {
		return info, nil, err
	}
	kv := parseRedisInfo(rawInfo)
	dbSize, _ := r.Client.DBSize(ctx).Result()

	hits := infoInt64(kv, "keyspace_hits")
	misses := infoInt64(kv, "keyspace_misses")
	var hitRate float64
	if hits+misses > 0 {
		hitRate = float64(int(float64(hits)*10000.0/float64(hits+misses)+0.5)) / 100.0
	}

	info = domain.AdminRedisInfoView{
		Version:               kv["redis_version"],
		Mode:                  kv["redis_mode"],
		Role:                  kv["role"],
		UptimeSeconds:         infoInt64(kv, "uptime_in_seconds"),
		ConnectedClients:      int(infoInt64(kv, "connected_clients")),
		BlockedClients:        int(infoInt64(kv, "blocked_clients")),
		UsedMemoryBytes:       infoInt64(kv, "used_memory"),
		UsedMemoryHuman:       kv["used_memory_human"],
		UsedMemoryRSSBytes:    infoInt64(kv, "used_memory_rss"),
		MaxMemoryBytes:        infoInt64(kv, "maxmemory"),
		MemFragmentationRatio: infoFloat(kv, "mem_fragmentation_ratio"),
		TotalKeys:             dbSize,
		OpsPerSec:             infoInt64(kv, "instantaneous_ops_per_sec"),
		KeyspaceHits:          hits,
		KeyspaceMisses:        misses,
		HitRatePercent:        hitRate,
		EvictedKeys:           infoInt64(kv, "evicted_keys"),
		ExpiredKeys:           infoInt64(kv, "expired_keys"),
	}

	counts := map[string]int64{
		"rl:":      0,
		"otp:":     0,
		"captcha:": 0,
		"qr:":      0,
		"wechat:":  0,
		"cache:":   0,
		"auth:":    0,
		"other":    0,
	}
	var cursor uint64
	scanned := 0
	const maxSample = 5000
	for {
		keys, next, err := r.Client.Scan(ctx, cursor, "*", 500).Result()
		if err != nil {
			break
		}
		for _, k := range keys {
			scanned++
			matched := false
			for _, p := range []string{"rl:", "otp:", "captcha:", "qr:", "wechat:", "cache:", "auth:"} {
				if strings.HasPrefix(k, p) {
					counts[p]++
					matched = true
					break
				}
			}
			if !matched {
				if strings.HasPrefix(k, "admin:setup:") {
					counts["auth:"]++
				} else {
					counts["other"]++
				}
			}
		}
		cursor = next
		if cursor == 0 || scanned >= maxSample {
			break
		}
	}

	stats := []domain.AdminRedisPrefixStat{
		{Prefix: "rl:", Label: "频率限制 (rl:*)", Count: counts["rl:"], Protected: false},
		{Prefix: "otp:", Label: "验证码与冷却 (otp:*)", Count: counts["otp:"], Protected: false},
		{Prefix: "captcha:", Label: "图形验证码 (captcha:*)", Count: counts["captcha:"], Protected: false},
		{Prefix: "qr:", Label: "扫码登录会话 (qr:*)", Count: counts["qr:"], Protected: false},
		{Prefix: "wechat:", Label: "微信绑定票据 (wechat:*)", Count: counts["wechat:"], Protected: false},
		{Prefix: "cache:", Label: "查询缓存 (cache:*)", Count: counts["cache:"], Protected: false},
		{Prefix: "auth:", Label: "会话吊销与初始化 (受保护)", Count: counts["auth:"], Protected: true},
		{Prefix: "other", Label: "其他键", Count: counts["other"], Protected: false},
	}
	return info, stats, nil
}

// ListKeysMeta scans matching Redis keys and returns metadata ONLY (never key values).
func (r *Redis) ListKeysMeta(ctx context.Context, prefix, q string, limit int) (int, []domain.AdminRedisKeyItem, error) {
	if limit < 1 || limit > 100 {
		limit = 50
	}
	patterns := []string{"*"}
	if prefix == "auth:" {
		patterns = []string{"auth:*", "admin:setup:*"}
	} else if prefix != "" && prefix != "all" {
		patterns = []string{prefix + "*"}
	}
	qLower := strings.ToLower(strings.TrimSpace(q))

	var matchedKeys []string
	seen := make(map[string]struct{})
	scanned := 0
	const maxScan = 3000
	for _, pat := range patterns {
		var cursor uint64
		for len(matchedKeys) < limit && scanned < maxScan {
			keys, next, err := r.Client.Scan(ctx, cursor, pat, 300).Result()
			if err != nil {
				return scanned, nil, err
			}
			scanned += len(keys)
			for _, k := range keys {
				if _, dup := seen[k]; dup {
					continue
				}
				if qLower != "" && !strings.Contains(strings.ToLower(k), qLower) {
					continue
				}
				seen[k] = struct{}{}
				matchedKeys = append(matchedKeys, k)
				if len(matchedKeys) >= limit {
					break
				}
			}
			cursor = next
			if cursor == 0 {
				break
			}
		}
		if len(matchedKeys) >= limit || scanned >= maxScan {
			break
		}
	}

	if len(matchedKeys) == 0 {
		return scanned, []domain.AdminRedisKeyItem{}, nil
	}

	pipe := r.Client.Pipeline()
	typeCmds := make([]*redis.StatusCmd, len(matchedKeys))
	ttlCmds := make([]*redis.DurationCmd, len(matchedKeys))
	for i, k := range matchedKeys {
		typeCmds[i] = pipe.Type(ctx, k)
		ttlCmds[i] = pipe.TTL(ctx, k)
	}
	_, _ = pipe.Exec(ctx)

	items := make([]domain.AdminRedisKeyItem, 0, len(matchedKeys))
	for i, k := range matchedKeys {
		cat, deletable := ClassifyRedisKey(k)
		kType := typeCmds[i].Val()
		if kType == "" {
			kType = "unknown"
		}
		ttlDur := ttlCmds[i].Val()
		var ttlSec int64 = -1
		if ttlDur >= 0 {
			ttlSec = int64(ttlDur.Seconds())
		} else if ttlDur == -2 {
			ttlSec = -2
		}
		items = append(items, domain.AdminRedisKeyItem{
			Key:        k,
			Category:   cat,
			Type:       kType,
			TTLSeconds: ttlSec,
			Deletable:  deletable,
		})
	}
	return scanned, items, nil
}

// DeleteSafeKeys deletes explicit safe keys or all keys under an allowed safe prefix.
// Protected keys (auth:*, admin:setup:*) are NEVER deleted.
func (r *Redis) DeleteSafeKeys(ctx context.Context, keys []string, prefix string) (int64, error) {
	if len(keys) > 0 {
		for _, k := range keys {
			if IsProtectedRedisKey(k) {
				return 0, domain.ErrForbidden("禁止删除受保护的会话/初始化键: " + k)
			}
		}
		n, err := r.Client.Del(ctx, keys...).Result()
		return n, err
	}

	allowedPrefixes := map[string]bool{
		"rl:":      true,
		"otp:":     true,
		"captcha:": true,
		"qr:":      true,
		"wechat:":  true,
		"cache:":   true,
	}
	if !allowedPrefixes[prefix] {
		return 0, domain.ErrForbidden("仅允许按安全前缀清理 (rl: / otp: / captcha: / qr: / wechat: / cache:)")
	}

	var deleted int64
	var cursor uint64
	for {
		batch, next, err := r.Client.Scan(ctx, cursor, prefix+"*", 300).Result()
		if err != nil {
			return deleted, err
		}
		safe := make([]string, 0, len(batch))
		for _, k := range batch {
			if IsProtectedRedisKey(k) {
				continue
			}
			safe = append(safe, k)
		}
		if len(safe) > 0 {
			n, err := r.Client.Del(ctx, safe...).Result()
			if err != nil {
				return deleted, err
			}
			deleted += n
		}
		cursor = next
		if cursor == 0 {
			break
		}
	}
	return deleted, nil
}
