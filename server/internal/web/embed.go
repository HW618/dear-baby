// Package web serves Go SSR pages (/invite/*, /join/*, /reset/*, /admin/*)
// and embedded static assets via embed.FS.
package web

import "embed"

// Assets holds embedded SSR templates and static files.
//
//go:embed templates/*.html static/*
var Assets embed.FS
