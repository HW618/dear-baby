package service

import (
	"testing"

	"github.com/HW618/dear-baby/server/internal/config"
)

func TestConfigHasEnvOverride(t *testing.T) {
	cfg := config.Config{EnvOverrides: []string{"storage.s3.endpoint", "storage.s3.bucket"}}
	if !configHasEnvOverride(cfg, "storage.s3.endpoint") {
		t.Fatal("expected storage.s3.endpoint override to be detected")
	}
	if configHasEnvOverride(cfg, "storage.s3.region") {
		t.Fatal("did not expect storage.s3.region override")
	}
	if configHasEnvOverride(config.Config{}, "storage.s3.endpoint") {
		t.Fatal("empty overrides must not match")
	}
}
