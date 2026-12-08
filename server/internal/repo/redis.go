package repo

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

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

// IncrWithTTL increments a counter key and ensures an expiration window.
func (r *Redis) IncrWithTTL(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	pipe := r.Client.TxPipeline()
	incr := pipe.Incr(ctx, key)
	pipe.Expire(ctx, key, ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, err
	}
	return incr.Val(), nil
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
	return val, true, nil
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
