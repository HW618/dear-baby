// Command adminctl is the break-glass operator tool. It requires shell access
// to the server host; it is intentionally not exposed over HTTP.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "reset-super" {
		log.Fatal("usage: adminctl reset-super --email <email> [--name <name>]")
	}
	fs := flag.NewFlagSet("reset-super", flag.ExitOnError)
	email := fs.String("email", "", "target admin email")
	name := fs.String("name", "平台超级管理员", "display name when creating")
	_ = fs.Parse(os.Args[2:])
	if *email == "" {
		log.Fatal("--email is required")
	}

	cfg := config.LoadFromEnv()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pg, err := repo.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer pg.Close()
	rdb, err := repo.NewRedis(ctx, cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB)
	if err != nil {
		log.Fatal(err)
	}
	defer rdb.Close()

	adminID, err := repo.NewAdminAuthRepo(pg).EnsureSuperAdmin(ctx, *email, *name)
	if err != nil {
		log.Fatal(err)
	}

	raw, err := domain.RandomURLToken(24)
	if err != nil {
		log.Fatal(err)
	}
	hash := domain.SHA256Hex(raw)
	if err := rdb.StoreAdminSetupToken(ctx, hash, adminID, 24*time.Hour); err != nil {
		log.Fatal(err)
	}
	if err := rdb.StoreAdminSetupCurrent(ctx, adminID, hash, 24*time.Hour); err != nil {
		log.Fatal(err)
	}
	ver, err := repo.NewAdminAuthRepo(pg).RevokeAllAdminSessions(ctx, adminID)
	if err != nil {
		log.Fatal(err)
	}
	_ = rdb.SetAdminTokenVersion(ctx, adminID, ver, cfg.JWTAccessTTL)
	if err := repo.NewAdminAuthRepo(pg).SetAdminMustChangePassword(ctx, adminID, true); err != nil {
		log.Fatal(err)
	}

	adminPath := cfg.AdminPath
	if adminPath == "" {
		adminPath = "/admin"
	}
	fmt.Printf("setup_url=%s%s/setup?token=%s\nexpires_at=%s\n",
		cfg.PublicBaseURL, adminPath, raw,
		time.Now().UTC().Add(24*time.Hour).Format(time.RFC3339))
}
