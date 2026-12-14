package repo

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"
)

func TestLocalStorageRoundTrip(t *testing.T) {
	root := t.TempDir()
	store, err := NewLocalStorage(context.Background(), root)
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}
	ctx := context.Background()

	payload := []byte("dear-baby-local-object")
	if _, err := store.PutObjectBytes(ctx, "families/f1/babies/b1/photo.png", "image/png", payload); err != nil {
		t.Fatalf("PutObjectBytes: %v", err)
	}
	if store.Backend() != "local" || store.Bucket() != LocalBucket {
		t.Fatalf("unexpected backend identity: %s/%s", store.Backend(), store.Bucket())
	}

	info, err := store.StatObject(ctx, "", "families/f1/babies/b1/photo.png")
	if err != nil {
		t.Fatalf("StatObject: %v", err)
	}
	if info.Size != int64(len(payload)) || info.ContentType != "image/png" {
		t.Fatalf("unexpected object info: %+v", info)
	}

	reader, err := store.OpenObjectRange(ctx, "", "families/f1/babies/b1/photo.png", 5, 8)
	if err != nil {
		t.Fatalf("OpenObjectRange: %v", err)
	}
	got, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil {
		t.Fatalf("read range: %v", err)
	}
	if string(got) != string(payload[5:9]) {
		t.Fatalf("range bytes = %q, want %q", got, payload[5:9])
	}

	if _, err := store.PresignPutObject(ctx, "k", "image/png", 3, time.Minute); err == nil {
		t.Fatalf("local presign must be unsupported")
	}

	if err := store.RemoveObject(ctx, "", "families/f1/babies/b1/photo.png"); err != nil {
		t.Fatalf("RemoveObject: %v", err)
	}
	if err := store.RemoveObject(ctx, "", "families/f1/babies/b1/photo.png"); err != nil {
		t.Fatalf("removing a missing object must be a no-op: %v", err)
	}
	if _, err := store.StatObject(ctx, "", "families/f1/babies/b1/photo.png"); err == nil {
		t.Fatalf("StatObject after removal must fail")
	}
}

func TestLocalStorageRejectsTraversal(t *testing.T) {
	store, err := NewLocalStorage(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"../escape", "a/../../escape", `..\escape`, "/", ""} {
		if _, err := store.StatObject(context.Background(), "", key); err == nil {
			t.Fatalf("key %q must be rejected", key)
		}
		if _, err := store.PutObjectBytes(context.Background(), key, "text/plain", []byte("x")); err == nil {
			t.Fatalf("write with key %q must be rejected", key)
		}
	}
}

func TestLocalStorageWriteSizeMismatch(t *testing.T) {
	store, err := NewLocalStorage(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	err = store.PutObjectStream(context.Background(), "a/b.bin", "application/octet-stream", strings.NewReader("abc"), 99)
	if err == nil {
		t.Fatalf("declared size mismatch must fail")
	}
	if _, statErr := store.StatObject(context.Background(), "", "a/b.bin"); statErr == nil {
		t.Fatalf("failed write must not leave an object behind")
	}
}
