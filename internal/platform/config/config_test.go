package config_test

import (
	"testing"

	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
)

func clearObjectEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"S3_ENDPOINT", "ENDPOINT",
		"S3_REGION", "REGION",
		"S3_BUCKET", "BUCKET",
		"S3_ACCESS_KEY", "ACCESS_KEY_ID",
		"S3_SECRET_KEY", "SECRET_ACCESS_KEY",
		"S3_PATH_STYLE",
	} {
		t.Setenv(k, "")
	}
}

func TestLoad_ObjectStorageDisabledWhenEmpty(t *testing.T) {
	clearObjectEnv(t)
	t.Setenv("APP_ENV", "local")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Object.Enabled() {
		t.Fatalf("expected object storage to be disabled when empty")
	}
	if cfg.Object.Region != "auto" {
		t.Fatalf("expected default region auto, got %q", cfg.Object.Region)
	}
}

func TestLoad_ObjectStorageRailwayNativeEnvVars(t *testing.T) {
	clearObjectEnv(t)
	t.Setenv("APP_ENV", "local")
	t.Setenv("ENDPOINT", "https://t3.storageapi.dev")
	t.Setenv("REGION", "auto")
	t.Setenv("BUCKET", "treatment-bucket-abc123")
	t.Setenv("ACCESS_KEY_ID", "tid_access")
	t.Setenv("SECRET_ACCESS_KEY", "tsec_secret")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cfg.Object.Enabled() {
		t.Fatalf("expected object storage enabled")
	}
	if cfg.Object.Endpoint != "https://t3.storageapi.dev" || cfg.Object.Bucket != "treatment-bucket-abc123" {
		t.Fatalf("unexpected object cfg: %+v", cfg.Object)
	}
	if cfg.Object.AccessKey != "tid_access" || cfg.Object.SecretKey != "tsec_secret" {
		t.Fatalf("unexpected credentials: %+v", cfg.Object)
	}
	if cfg.Object.PathStyle {
		t.Fatalf("expected PathStyle=false by default for Railway virtual-hosted style")
	}
}

func TestLoad_ObjectStorageS3PrefixOverridesRailwayNative(t *testing.T) {
	clearObjectEnv(t)
	t.Setenv("APP_ENV", "local")
	t.Setenv("ENDPOINT", "https://fallback.example")
	t.Setenv("S3_ENDPOINT", "https://primary.example")
	t.Setenv("S3_BUCKET", "primary-bucket")
	t.Setenv("S3_ACCESS_KEY", "ak")
	t.Setenv("S3_SECRET_KEY", "sk")
	t.Setenv("S3_PATH_STYLE", "true")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Object.Endpoint != "https://primary.example" || cfg.Object.Bucket != "primary-bucket" || !cfg.Object.PathStyle {
		t.Fatalf("unexpected override cfg: %+v", cfg.Object)
	}
}

func TestLoad_ObjectStoragePartialConfigFails(t *testing.T) {
	clearObjectEnv(t)
	t.Setenv("APP_ENV", "local")
	t.Setenv("S3_BUCKET", "only-bucket-set")

	if _, err := config.Load(); err == nil {
		t.Fatalf("expected error for partial S3 config")
	}
}

