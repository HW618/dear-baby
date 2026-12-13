package repo

import (
	"context"
	"errors"
	"io"
	"time"
)

// ObjectInfo is the backend-neutral metadata returned by StatObject. It
// deliberately hides the S3 client type so services depend only on the
// ObjectStore contract.
type ObjectInfo struct {
	Size        int64
	ContentType string
	ETag        string
}

// ErrPresignUnsupported is returned when a backend cannot issue direct
// presigned upload URLs. Local storage only accepts server-side uploads (TUS),
// which is the V1.3 client contract.
var ErrPresignUnsupported = errors.New("object storage backend does not support presigned direct uploads")

// ObjectStore is the pluggable object storage contract. Exactly one backend is
// active at a time: local (DATA_DIR/media) or S3/MinIO.
type ObjectStore interface {
	// Backend returns "local" or "s3".
	Backend() string
	// Bucket returns the logical bucket recorded with storage objects.
	Bucket() string
	// SignedTTLSeconds is the configured presign TTL (0 for local).
	SignedTTLSeconds() int
	EnsureBucket(ctx context.Context) error
	Ping(ctx context.Context) (int, error)
	TestReadWrite(ctx context.Context) (int, error)
	PresignPutObject(ctx context.Context, objectKey, contentType string, sizeBytes int64, ttl time.Duration) (string, error)
	PresignGetObject(ctx context.Context, bucket, objectKey string, ttl time.Duration) (string, error)
	StatObject(ctx context.Context, bucket, objectKey string) (ObjectInfo, error)
	RemoveObject(ctx context.Context, bucket, objectKey string) error
	PutObjectBytes(ctx context.Context, objectKey, contentType string, data []byte) (string, error)
	PutObjectStream(ctx context.Context, objectKey, contentType string, body io.Reader, size int64) error
	OpenObjectRange(ctx context.Context, bucket, objectKey string, start, end int64) (io.ReadCloser, error)
	// UpdateConfig applies S3 runtime overrides. Local backends return
	// ErrPresignUnsupported-compatible errors because they have no S3 settings.
	UpdateConfig(cfg StorageConfigParams) error
}

var (
	_ ObjectStore = (*Storage)(nil)
	_ ObjectStore = (*LocalStorage)(nil)
)
