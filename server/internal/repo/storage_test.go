package repo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStorageStatObjectFallsBackToPublicEndpoint(t *testing.T) {
	internalSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Not Found", http.StatusNotFound)
	}))
	defer internalSrv.Close()

	publicSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", "123")
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("ETag", "\"abc123\"")
			w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Error(w, "Unexpected", http.StatusBadRequest)
	}))
	defer publicSrv.Close()

	s := &Storage{}
	err := s.UpdateConfig(StorageConfigParams{
		Endpoint:       internalSrv.URL,
		PublicEndpoint: publicSrv.URL,
		Region:         "us-east-1",
		Bucket:         "dear-baby-dev",
		AccessKey:      "test-ak",
		SecretKey:      "test-sk",
		UsePathStyle:   true,
		SignedURLTTL:   15 * time.Minute,
	})
	if err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}

	info, err := s.StatObject(context.Background(), "", "families/1/babies/1/avatar.png")
	if err != nil {
		t.Fatalf("expected StatObject fallback to succeed, got err: %v", err)
	}
	if info.Size != 123 || info.ContentType != "image/png" {
		t.Fatalf("unexpected object info: %+v", info)
	}
}
