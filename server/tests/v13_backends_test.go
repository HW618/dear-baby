package tests

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/google/uuid"
)

// TestV13EphemeralKVBackend exercises the cache=none backend against the
// configured PostgreSQL database. It needs no Redis and no S3.
func TestV13EphemeralKVBackend(t *testing.T) {
	cfg := config.LoadFromEnv()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pg, err := repo.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Skipf("skipping integration test (postgres unreachable): %v", err)
	}
	defer pg.Close()

	kv := repo.NewEphemeralKV(pg)
	if kv.Backend() != "none" {
		t.Fatalf("backend = %q, want none", kv.Backend())
	}
	if _, err := kv.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}

	key := "rl:test:" + uuid.NewString()
	for i := int64(1); i <= 3; i++ {
		got, err := kv.IncrWithTTL(ctx, key, time.Minute)
		if err != nil {
			t.Fatalf("IncrWithTTL: %v", err)
		}
		if got != i {
			t.Fatalf("IncrWithTTL = %d, want %d", got, i)
		}
	}
	if n, err := kv.GetInt(ctx, key); err != nil || n != 3 {
		t.Fatalf("GetInt = %d, %v; want 3", n, err)
	}

	memberID := uuid.NewString()
	if err := kv.SetMemberTokenVersion(ctx, memberID, 7, time.Minute); err != nil {
		t.Fatalf("SetMemberTokenVersion: %v", err)
	}
	if v, ok, err := kv.GetMemberTokenVersion(ctx, memberID); err != nil || !ok || v != 7 {
		t.Fatalf("GetMemberTokenVersion = %d, %v, %v", v, ok, err)
	}

	captchaID := uuid.NewString()
	if err := kv.StoreCaptcha(ctx, captchaID, "ab12", time.Minute); err != nil {
		t.Fatalf("StoreCaptcha: %v", err)
	}
	if ok, err := kv.VerifyAndConsumeCaptcha(ctx, captchaID, "AB12"); err != nil || !ok {
		t.Fatalf("captcha verify = %v, %v", ok, err)
	}
	if ok, _ := kv.VerifyAndConsumeCaptcha(ctx, captchaID, "AB12"); ok {
		t.Fatalf("captcha must be single use")
	}

	short := "rl:ttl:" + uuid.NewString()
	if _, err := kv.IncrWithTTL(ctx, short, 300*time.Millisecond); err != nil {
		t.Fatalf("short IncrWithTTL: %v", err)
	}
	time.Sleep(450 * time.Millisecond)
	if n, err := kv.GetInt(ctx, short); err != nil || n != 0 {
		t.Fatalf("expired key = %d, %v; want 0", n, err)
	}

	if err := kv.Del(ctx, key, "auth:member_ver:"+memberID); err != nil {
		t.Fatalf("Del: %v", err)
	}
}

// TestV13LocalStorageBackend exercises the storage=local backend.
func TestV13LocalStorageBackend(t *testing.T) {
	ctx := context.Background()
	store, err := repo.NewLocalStorage(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}
	payload := []byte("dear-baby-local")
	key := "families/f/babies/b/media.bin"
	if _, err := store.PutObjectBytes(ctx, key, "application/octet-stream", payload); err != nil {
		t.Fatalf("PutObjectBytes: %v", err)
	}
	info, err := store.StatObject(ctx, "", key)
	if err != nil || info.Size != int64(len(payload)) {
		t.Fatalf("StatObject = %+v, %v", info, err)
	}
	reader, err := store.OpenObjectRange(ctx, "", key, 0, 4)
	if err != nil {
		t.Fatalf("OpenObjectRange: %v", err)
	}
	got, _ := io.ReadAll(reader)
	_ = reader.Close()
	if string(got) != "dear-" {
		t.Fatalf("range = %q", got)
	}
	if err := store.RemoveObject(ctx, "", key); err != nil {
		t.Fatalf("RemoveObject: %v", err)
	}
}
