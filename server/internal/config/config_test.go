package config

import (
	"net/url"
	"testing"
)

func TestLoadFromEnvRebuildsDatabaseURLOnPostgresOverrides(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://olduser:oldpass@127.0.0.1:5433/olddb?sslmode=require")
	t.Setenv("POSTGRES_HOST", "db.internal")
	t.Setenv("POSTGRES_PORT", "5432")
	t.Setenv("POSTGRES_DB", "prod_db")
	t.Setenv("POSTGRES_USER", "prod_user")
	t.Setenv("POSTGRES_PASSWORD", "s3cr3t!")

	cfg := LoadFromEnv()
	if cfg.PostgresHost != "db.internal" || cfg.PostgresPort != 5432 || cfg.PostgresDB != "prod_db" || cfg.PostgresUser != "prod_user" || cfg.PostgresPassword != "s3cr3t!" {
		t.Fatalf("unexpected postgres fields: %+v", cfg)
	}
	u, err := url.Parse(cfg.DatabaseURL)
	if err != nil {
		t.Fatalf("parse rebuilt DatabaseURL: %v", err)
	}
	if u.Host != "db.internal:5432" || u.Path != "/prod_db" {
		t.Fatalf("DatabaseURL host/path = %s%s, want db.internal:5432/prod_db", u.Host, u.Path)
	}
	if u.User == nil || u.User.Username() != "prod_user" {
		t.Fatalf("DatabaseURL user = %v, want prod_user", u.User)
	}
	if pw, ok := u.User.Password(); !ok || pw != "s3cr3t!" {
		t.Fatalf("DatabaseURL password mismatch: ok=%v", ok)
	}
	if got := u.Query().Get("sslmode"); got != "require" {
		t.Fatalf("DatabaseURL sslmode = %q, want require", got)
	}
}

func TestNormalizeConfigAdminPathDelegatesToDomain(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"/ops-portal", "/ops-portal"},
		{"ops_portal/", "/ops_portal"},
		{"/favicon.ico", "/admin"},
		{"/robots.txt", "/admin"},
		{"/bad path!", "/admin"},
		{"", "/admin"},
	}
	for _, tc := range cases {
		if got := normalizeConfigAdminPath(tc.in); got != tc.want {
			t.Errorf("normalizeConfigAdminPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestLoadFromEnvS3UsePathStyleUsesGetBool(t *testing.T) {
	t.Setenv("S3_USE_PATH_STYLE", "1")
	if !LoadFromEnv().S3UsePathStyle {
		t.Fatal("S3_USE_PATH_STYLE=1 should be true")
	}
	t.Setenv("S3_USE_PATH_STYLE", "0")
	if LoadFromEnv().S3UsePathStyle {
		t.Fatal("S3_USE_PATH_STYLE=0 should be false")
	}
}
