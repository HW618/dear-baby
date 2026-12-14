package repo

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// LocalStorage writes objects under a single root directory (DATA_DIR/media by
// default). Object keys use forward slashes; the bucket name is a logical label
// recorded with storage objects and never exposed to clients.
type LocalStorage struct {
	rootDir string
}

// LocalBucket is the logical bucket name recorded for local objects.
const LocalBucket = "local"

// NewLocalStorage opens the local object store and ensures the root exists.
func NewLocalStorage(ctx context.Context, rootDir string) (*LocalStorage, error) {
	if strings.TrimSpace(rootDir) == "" {
		return nil, fmt.Errorf("local storage root directory is required")
	}
	s := &LocalStorage{rootDir: filepath.Clean(rootDir)}
	if err := s.EnsureBucket(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// Backend identifies the local object store.
func (s *LocalStorage) Backend() string { return "local" }

// Bucket returns the logical bucket name for local objects.
func (s *LocalStorage) Bucket() string { return LocalBucket }

// SignedTTLSeconds is always 0 because local objects are served through the
// signed media proxy, not presigned URLs.
func (s *LocalStorage) SignedTTLSeconds() int { return 0 }

// EnsureBucket creates the storage root.
func (s *LocalStorage) EnsureBucket(ctx context.Context) error {
	if err := os.MkdirAll(s.rootDir, 0o700); err != nil {
		return fmt.Errorf("create local storage root: %w", err)
	}
	return nil
}

// Ping verifies the root exists and is writable.
func (s *LocalStorage) Ping(ctx context.Context) (int, error) {
	start := time.Now()
	if err := os.MkdirAll(s.rootDir, 0o700); err != nil {
		return int(time.Since(start).Milliseconds()), err
	}
	probe, err := os.CreateTemp(s.rootDir, ".ping-*")
	if err != nil {
		return int(time.Since(start).Milliseconds()), fmt.Errorf("local storage is not writable: %w", err)
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return int(time.Since(start).Milliseconds()), nil
}

// TestReadWrite writes and removes a probe file.
func (s *LocalStorage) TestReadWrite(ctx context.Context) (int, error) {
	start := time.Now()
	if err := s.PutObjectStream(ctx, ".healthcheck/probe.txt", "text/plain", strings.NewReader("dear-baby-ok"), 12); err != nil {
		return int(time.Since(start).Milliseconds()), err
	}
	if _, err := s.StatObject(ctx, "", ".healthcheck/probe.txt"); err != nil {
		return int(time.Since(start).Milliseconds()), err
	}
	_ = s.RemoveObject(ctx, "", ".healthcheck/probe.txt")
	return int(time.Since(start).Milliseconds()), nil
}

// PresignPutObject is unsupported for local storage: the V1.3 client uploads
// through TUS so bytes always pass through the server.
func (s *LocalStorage) PresignPutObject(ctx context.Context, objectKey, contentType string, sizeBytes int64, ttl time.Duration) (string, error) {
	return "", ErrPresignUnsupported
}

// PresignGetObject is unsupported for local storage; media is served by the
// signed proxy endpoint.
func (s *LocalStorage) PresignGetObject(ctx context.Context, bucket, objectKey string, ttl time.Duration) (string, error) {
	return "", ErrPresignUnsupported
}

// StatObject returns local file metadata.
func (s *LocalStorage) StatObject(ctx context.Context, bucket, objectKey string) (ObjectInfo, error) {
	full, err := s.resolve(objectKey)
	if err != nil {
		return ObjectInfo{}, err
	}
	info, err := os.Stat(full)
	if err != nil {
		return ObjectInfo{}, err
	}
	if info.IsDir() {
		return ObjectInfo{}, fmt.Errorf("object key %q is a directory", objectKey)
	}
	ct := mime.TypeByExtension(filepath.Ext(full))
	if ct == "" {
		ct = "application/octet-stream"
	}
	return ObjectInfo{Size: info.Size(), ContentType: ct}, nil
}

// RemoveObject deletes a local object; a missing object is not an error.
func (s *LocalStorage) RemoveObject(ctx context.Context, bucket, objectKey string) error {
	full, err := s.resolve(objectKey)
	if err != nil {
		return err
	}
	if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// PutObjectBytes writes raw bytes and returns the logical bucket.
func (s *LocalStorage) PutObjectBytes(ctx context.Context, objectKey, contentType string, data []byte) (string, error) {
	if err := s.PutObjectStream(ctx, objectKey, contentType, bytes.NewReader(data), int64(len(data))); err != nil {
		return "", err
	}
	return LocalBucket, nil
}

// PutObjectStream writes an object atomically (temp file + rename).
func (s *LocalStorage) PutObjectStream(ctx context.Context, objectKey, contentType string, body io.Reader, size int64) error {
	full, err := s.resolve(objectKey)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		return fmt.Errorf("create object directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(full), ".upload-*")
	if err != nil {
		return fmt.Errorf("create temp object: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	written, err := io.Copy(tmp, body)
	if err != nil {
		cleanup()
		return fmt.Errorf("write object: %w", err)
	}
	if size > 0 && written != size {
		cleanup()
		return fmt.Errorf("object size mismatch: declared %d, wrote %d", size, written)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync object: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close object: %w", err)
	}
	if err := os.Rename(tmpName, full); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("replace object: %w", err)
	}
	return nil
}

// OpenObjectRange opens a byte range. start/end are inclusive; end < 0 reads to
// the end of the file.
func (s *LocalStorage) OpenObjectRange(ctx context.Context, bucket, objectKey string, start, end int64) (io.ReadCloser, error) {
	full, err := s.resolve(objectKey)
	if err != nil {
		return nil, err
	}
	fh, err := os.Open(full)
	if err != nil {
		return nil, err
	}
	info, err := fh.Stat()
	if err != nil {
		_ = fh.Close()
		return nil, err
	}
	size := info.Size()
	if start < 0 {
		start = 0
	}
	if start > size {
		_ = fh.Close()
		return nil, fmt.Errorf("range start %d beyond object size %d", start, size)
	}
	if end < 0 || end >= size {
		end = size - 1
	}
	if end < start {
		_ = fh.Close()
		return nil, fmt.Errorf("invalid range %d-%d", start, end)
	}
	length := end - start + 1
	if _, err := fh.Seek(start, io.SeekStart); err != nil {
		_ = fh.Close()
		return nil, err
	}
	return &localRangeReader{Reader: io.LimitReader(fh, length), closer: fh}, nil
}

// UpdateConfig rejects S3 settings for the local backend.
func (s *LocalStorage) UpdateConfig(cfg StorageConfigParams) error {
	return fmt.Errorf("local object storage does not accept S3 settings")
}

type localRangeReader struct {
	io.Reader
	closer io.Closer
}

func (r *localRangeReader) Close() error { return r.closer.Close() }

// resolve maps an object key to an absolute path inside the root, rejecting
// traversal and absolute keys.
func (s *LocalStorage) resolve(objectKey string) (string, error) {
	key := strings.TrimSpace(objectKey)
	if key == "" {
		return "", fmt.Errorf("object key is required")
	}
	if strings.Contains(key, "\\") || strings.ContainsRune(key, '\x00') {
		return "", fmt.Errorf("invalid object key")
	}
	for _, segment := range strings.Split(key, "/") {
		if segment == ".." {
			return "", fmt.Errorf("invalid object key")
		}
	}
	cleaned := path.Clean("/" + key)
	if cleaned == "/" || strings.HasPrefix(cleaned, "/..") {
		return "", fmt.Errorf("invalid object key")
	}
	full := filepath.Join(s.rootDir, filepath.FromSlash(strings.TrimPrefix(cleaned, "/")))
	rel, err := filepath.Rel(s.rootDir, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("object key escapes storage root")
	}
	return full, nil
}
