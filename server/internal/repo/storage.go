package repo

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// StorageConfigParams specifies S3/MinIO connection settings.
type StorageConfigParams struct {
	Endpoint       string
	PublicEndpoint string
	Region         string
	Bucket         string
	AccessKey      string
	SecretKey      string
	UsePathStyle   bool
	SignedURLTTL   time.Duration
}

// Storage wraps MinIO internal + public presigning clients.
type Storage struct {
	mu           sync.RWMutex
	cfg          StorageConfigParams
	client       *minio.Client
	signerClient *minio.Client
}

// NewStorage creates a Storage wrapper and ensures the target bucket exists.
func NewStorage(ctx context.Context, cfg StorageConfigParams) (*Storage, error) {
	s := &Storage{}
	if err := s.UpdateConfig(cfg); err != nil {
		return nil, err
	}
	if err := s.EnsureBucket(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// UpdateConfig hot-reloads storage endpoints, bucket, and credentials.
func (s *Storage) UpdateConfig(cfg StorageConfigParams) error {
	if cfg.SignedURLTTL <= 0 {
		cfg.SignedURLTTL = 15 * time.Minute
	}
	client, err := newMinioClient(cfg.Endpoint, cfg.Region, cfg.AccessKey, cfg.SecretKey, cfg.UsePathStyle)
	if err != nil {
		return fmt.Errorf("init s3 client: %w", err)
	}
	pubEndpoint := strings.TrimSpace(cfg.PublicEndpoint)
	if pubEndpoint == "" {
		pubEndpoint = cfg.Endpoint
	}
	signer := client
	if pubEndpoint != cfg.Endpoint {
		signer, err = newMinioClient(pubEndpoint, cfg.Region, cfg.AccessKey, cfg.SecretKey, cfg.UsePathStyle)
		if err != nil {
			return fmt.Errorf("init s3 public signer: %w", err)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = cfg
	s.client = client
	s.signerClient = signer
	return nil
}

func newMinioClient(rawEndpoint, region, accessKey, secretKey string, pathStyle bool) (*minio.Client, error) {
	u, err := url.Parse(strings.TrimSpace(rawEndpoint))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("invalid endpoint %q", rawEndpoint)
	}
	secure := strings.EqualFold(u.Scheme, "https")
	lookup := minio.BucketLookupAuto
	if pathStyle {
		lookup = minio.BucketLookupPath
	}
	return minio.New(u.Host, &minio.Options{
		Creds:        credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure:       secure,
		Region:       region,
		BucketLookup: lookup,
	})
}

func (s *Storage) snapshot() (StorageConfigParams, *minio.Client, *minio.Client) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg, s.client, s.signerClient
}

// Backend identifies the S3 object store.
func (s *Storage) Backend() string { return "s3" }

// Bucket returns the currently active bucket name.
func (s *Storage) Bucket() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.Bucket
}

// SignedTTLSeconds returns the configured presigned URL expiry in seconds.
func (s *Storage) SignedTTLSeconds() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return int(s.cfg.SignedURLTTL.Seconds())
}

// EnsureBucket ensures the active bucket exists.
func (s *Storage) EnsureBucket(ctx context.Context) error {
	cfg, client, _ := s.snapshot()
	exists, err := client.BucketExists(ctx, cfg.Bucket)
	if err != nil {
		return err
	}
	if !exists {
		return client.MakeBucket(ctx, cfg.Bucket, minio.MakeBucketOptions{Region: cfg.Region})
	}
	return nil
}

// Ping checks bucket reachability and returns latency in ms.
func (s *Storage) Ping(ctx context.Context) (int, error) {
	cfg, client, _ := s.snapshot()
	start := time.Now()
	exists, err := client.BucketExists(ctx, cfg.Bucket)
	lat := int(time.Since(start).Milliseconds())
	if err != nil {
		return lat, err
	}
	if !exists {
		return lat, fmt.Errorf("bucket %q does not exist", cfg.Bucket)
	}
	return lat, nil
}

// TestReadWrite writes a tiny probe object, reads its stat, and removes it.
func (s *Storage) TestReadWrite(ctx context.Context) (int, error) {
	cfg, client, _ := s.snapshot()
	start := time.Now()
	probeKey := fmt.Sprintf(".healthcheck/probe-%d.txt", time.Now().UnixNano())
	data := []byte("dear-baby-ok")
	_, err := client.PutObject(ctx, cfg.Bucket, probeKey, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{
		ContentType: "text/plain",
	})
	if err != nil {
		return int(time.Since(start).Milliseconds()), err
	}
	if _, err := client.StatObject(ctx, cfg.Bucket, probeKey, minio.StatObjectOptions{}); err != nil {
		return int(time.Since(start).Milliseconds()), err
	}
	_ = client.RemoveObject(ctx, cfg.Bucket, probeKey, minio.RemoveObjectOptions{})
	return int(time.Since(start).Milliseconds()), nil
}

// PresignPutObject generates a presigned PUT URL bound to exact Content-Type and Content-Length.
func (s *Storage) PresignPutObject(ctx context.Context, objectKey, contentType string, sizeBytes int64, ttl time.Duration) (string, error) {
	cfg, _, signer := s.snapshot()
	if ttl <= 0 {
		ttl = cfg.SignedURLTTL
	}
	hdr := make(http.Header)
	if strings.TrimSpace(contentType) != "" {
		hdr.Set("Content-Type", strings.TrimSpace(contentType))
	}
	if sizeBytes > 0 {
		hdr.Set("Content-Length", strconv.FormatInt(sizeBytes, 10))
	}
	u, err := signer.PresignHeader(ctx, http.MethodPut, cfg.Bucket, objectKey, ttl, nil, hdr)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

// StatObject fetches metadata (size, content-type) for an uploaded object in S3/MinIO.
// Falls back to the public signer client if the internal endpoint check fails.
func (s *Storage) StatObject(ctx context.Context, bucket, objectKey string) (ObjectInfo, error) {
	cfg, client, signer := s.snapshot()
	if bucket == "" {
		bucket = cfg.Bucket
	}
	info, err := client.StatObject(ctx, bucket, objectKey, minio.StatObjectOptions{})
	if err != nil && signer != nil && signer != client {
		if pubInfo, pubErr := signer.StatObject(ctx, bucket, objectKey, minio.StatObjectOptions{}); pubErr == nil {
			info, err = pubInfo, nil
		}
	}
	return ObjectInfo{Size: info.Size, ContentType: info.ContentType, ETag: info.ETag}, err
}

// PresignGetObject generates a presigned GET URL using the public endpoint signer.
func (s *Storage) PresignGetObject(ctx context.Context, bucket, objectKey string, ttl time.Duration) (string, error) {
	cfg, _, signer := s.snapshot()
	if bucket == "" {
		bucket = cfg.Bucket
	}
	if ttl <= 0 {
		ttl = cfg.SignedURLTTL
	}
	u, err := signer.PresignedGetObject(ctx, bucket, objectKey, ttl, nil)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

// RemoveObject deletes an object from S3/MinIO (ignores missing object error).
func (s *Storage) RemoveObject(ctx context.Context, bucket, objectKey string) error {
	cfg, client, signer := s.snapshot()
	if bucket == "" {
		bucket = cfg.Bucket
	}
	err := client.RemoveObject(ctx, bucket, objectKey, minio.RemoveObjectOptions{})
	if err != nil && signer != nil && signer != client {
		if pubErr := signer.RemoveObject(ctx, bucket, objectKey, minio.RemoveObjectOptions{}); pubErr == nil {
			return nil
		}
	}
	return err
}

// PutObjectBytes uploads raw bytes to the configured bucket.
func (s *Storage) PutObjectBytes(ctx context.Context, objectKey, contentType string, data []byte) (string, error) {
	cfg, client, _ := s.snapshot()
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	_, err := client.PutObject(ctx, cfg.Bucket, objectKey, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{
		ContentType: contentType,
	})
	return cfg.Bucket, err
}

// PutObjectStream uploads an object from a stream with an explicit size.
func (s *Storage) PutObjectStream(ctx context.Context, objectKey, contentType string, body io.Reader, size int64) error {
	cfg, client, _ := s.snapshot()
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	_, err := client.PutObject(ctx, cfg.Bucket, objectKey, body, size, minio.PutObjectOptions{ContentType: contentType})
	return err
}

// OpenObjectRange opens an object for reading. start/end are inclusive byte
// offsets; pass end < 0 to read to the end.
func (s *Storage) OpenObjectRange(ctx context.Context, bucket, objectKey string, start, end int64) (io.ReadCloser, error) {
	cfg, client, _ := s.snapshot()
	if bucket == "" {
		bucket = cfg.Bucket
	}
	opts := minio.GetObjectOptions{}
	if start > 0 || end >= 0 {
		if err := opts.SetRange(start, end); err != nil {
			return nil, err
		}
	}
	obj, err := client.GetObject(ctx, bucket, objectKey, opts)
	if err != nil {
		return nil, err
	}
	// Force the request now so HTTP status errors surface before streaming.
	if _, err := obj.Stat(); err != nil {
		_ = obj.Close()
		return nil, err
	}
	return obj, nil
}
