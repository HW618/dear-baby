package migrate

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArchiveCLIRejectsMissingOut(t *testing.T) {
	var out, errOut bytes.Buffer
	code := RunArchiveCLI([]string{"export", "--from", "sqlite", "--dsn", filepath.Join(t.TempDir(), "x.db")}, &out, &errOut)
	if code != 2 {
		t.Fatalf("code = %d, stderr = %s", code, errOut.String())
	}
}

func TestArchiveCLIUnknownSubcommand(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := RunArchiveCLI([]string{"nope"}, &out, &errOut); code != 2 {
		t.Fatalf("code = %d", code)
	}
}

func TestMigrateCLIRejectsUnknownSecretProfile(t *testing.T) {
	var out, errOut bytes.Buffer
	dir := t.TempDir()
	code := RunMigrateCLI([]string{
		"--from", "sqlite", "--from-dsn", filepath.Join(dir, "src.db"),
		"--to", "sqlite", "--to-dsn", filepath.Join(dir, "dst.db"),
		"--secrets", "bogus",
	}, &out, &errOut)
	if code != 2 {
		t.Fatalf("code = %d, stderr = %s", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "invalid --identity or --secrets value") {
		t.Fatalf("stderr = %q, want the profile validation message", errOut.String())
	}
}

func TestArchiveCLIRoundTripSQLite(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)

	archivePath := filepath.Join(t.TempDir(), "roundtrip.tar.gz")
	var out, errOut bytes.Buffer
	if code := RunArchiveCLI([]string{
		"export", "--from", "sqlite", "--dsn", src.dsn, "--out", archivePath,
	}, &out, &errOut); code != 0 {
		t.Fatalf("export code = %d, stderr = %s", code, errOut.String())
	}
	var manifest Manifest
	if err := json.Unmarshal(out.Bytes(), &manifest); err != nil {
		t.Fatalf("manifest JSON: %v\nstdout = %s", err, out.String())
	}
	if manifest.SourceBackend != BackendSQLite {
		t.Fatalf("manifest source backend = %q", manifest.SourceBackend)
	}
	if manifest.Tables == 0 || manifest.Rows == 0 {
		t.Fatalf("manifest tables = %d rows = %d", manifest.Tables, manifest.Rows)
	}

	targetPath := filepath.Join(t.TempDir(), "target.db")
	out.Reset()
	errOut.Reset()
	if code := RunArchiveCLI([]string{
		"import", "--to", "sqlite", "--dsn", targetPath, "--in", archivePath,
	}, &out, &errOut); code != 0 {
		t.Fatalf("import code = %d, stderr = %s", code, errOut.String())
	}
	var report Report
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("report JSON: %v\nstdout = %s", err, out.String())
	}
	if !report.Verified {
		t.Fatalf("report verified = false: %#v", report)
	}
	assertArchivedFamily(t, targetPath)

	out.Reset()
	errOut.Reset()
	if code := RunArchiveCLI([]string{
		"import", "--to", "sqlite", "--dsn", targetPath, "--in", archivePath,
	}, &out, &errOut); code != 3 {
		t.Fatalf("second import code = %d, want 3; stderr = %s", code, errOut.String())
	}
}

func TestArchiveCLIRejectsInvalidArchive(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	validPath := filepath.Join(t.TempDir(), "valid.tar.gz")
	if _, err := Export(ctx, Options{
		SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: validPath,
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(validPath)
	if err != nil {
		t.Fatal(err)
	}

	cases := map[string][]byte{
		"corrupt":   []byte("this is not a gzip archive"),
		"truncated": raw[:64],
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			archivePath := filepath.Join(t.TempDir(), name+".tar.gz")
			if err := os.WriteFile(archivePath, content, 0600); err != nil {
				t.Fatal(err)
			}
			targetPath := filepath.Join(t.TempDir(), "target.db")
			var out, errOut bytes.Buffer
			code := RunArchiveCLI([]string{
				"import", "--to", "sqlite", "--dsn", targetPath, "--in", archivePath,
			}, &out, &errOut)
			if code != 2 {
				t.Fatalf("code = %d, want 2; stderr = %s", code, errOut.String())
			}
		})
	}
}

func TestMigrateCLIKeepArchive(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)

	targetPath := filepath.Join(t.TempDir(), "target.db")
	archivePath := filepath.Join(t.TempDir(), "kept.tar.gz")
	var out, errOut bytes.Buffer
	code := RunMigrateCLI([]string{
		"--from", "sqlite", "--from-dsn", src.dsn,
		"--to", "sqlite", "--to-dsn", targetPath,
		"--keep-archive", archivePath,
	}, &out, &errOut)
	if code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, errOut.String())
	}
	if _, err := os.Stat(archivePath); err != nil {
		t.Fatalf("kept archive: %v", err)
	}
	ar, err := openArchive(archivePath)
	if err != nil {
		t.Fatalf("open kept archive: %v", err)
	}
	ar.Close()
	assertArchivedFamily(t, targetPath)
}

func TestMigrateCLITempArchiveCleanup(t *testing.T) {
	// Isolate TMPDIR so a concurrent test run on the same machine cannot
	// perturb the before/after snapshot.
	t.Setenv("TMPDIR", t.TempDir())
	before := migrateTempFiles(t)
	if len(before) != 0 {
		t.Fatalf("isolated TMPDIR is not empty: %#v", before)
	}

	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	targetPath := filepath.Join(t.TempDir(), "target.db")
	var out, errOut bytes.Buffer
	code := RunMigrateCLI([]string{
		"--from", "sqlite", "--from-dsn", src.dsn,
		"--to", "sqlite", "--to-dsn", targetPath,
	}, &out, &errOut)
	if code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, errOut.String())
	}
	assertArchivedFamily(t, targetPath)

	after := migrateTempFiles(t)
	for path := range after {
		if !before[path] {
			t.Fatalf("migrate left a temporary archive behind: %s", path)
		}
	}
}

func TestMigrateCLITempArchiveCleanupOnFailure(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	var out, errOut bytes.Buffer
	code := RunMigrateCLI([]string{
		"--from", "sqlite", "--from-dsn", filepath.Join(t.TempDir(), "missing.db"),
		"--to", "sqlite", "--to-dsn", filepath.Join(t.TempDir(), "target.db"),
	}, &out, &errOut)
	if code != 4 {
		t.Fatalf("code = %d, stderr = %s", code, errOut.String())
	}
	if got := migrateTempFiles(t); len(got) != 0 {
		t.Fatalf("failed migrate left temporary archives: %#v", got)
	}
}

func migrateTempFiles(t *testing.T) map[string]bool {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(os.TempDir(), "dearbaby-migrate-*"))
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]bool, len(matches))
	for _, path := range matches {
		out[path] = true
	}
	return out
}

func assertArchivedFamily(t *testing.T, path string) {
	t.Helper()
	ctx := context.Background()
	d, err := openDB(ctx, BackendSQLite, path, false)
	if err != nil {
		t.Fatalf("open target %s: %v", path, err)
	}
	defer d.Close()
	var name string
	if err := d.QueryRow(ctx, `SELECT name FROM families WHERE id = $1`,
		"11111111-1111-4111-8111-111111111111").Scan(&name); err != nil {
		t.Fatalf("read seeded family: %v", err)
	}
	if name != "测试之家" {
		t.Fatalf("family name = %q", name)
	}
}
