package migrate

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/HW618/dear-baby/server/internal/config"
)

// RunArchiveCLI handles: archive export|import.
func RunArchiveCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: dearbaby-server archive export|import [flags]")
		return 2
	}
	switch args[0] {
	case "export":
		return runExportCLI(args[1:], stdout, stderr)
	case "import":
		return runImportCLI(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown archive subcommand %q\n", args[0])
		return 2
	}
}

// RunMigrateCLI handles: migrate --from --to. It exports to a temporary
// archive and immediately imports it unless --keep-archive names a path.
func RunMigrateCLI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	from := fs.String("from", "", "source backend: sqlite|postgres")
	fromDSN := fs.String("from-dsn", "", "source SQLite path or PostgreSQL DSN")
	to := fs.String("to", "", "target backend: sqlite|postgres")
	toDSN := fs.String("to-dsn", "", "target SQLite path or PostgreSQL DSN")
	dropMedia := fs.Bool("drop-media", false, "drop media metadata and clear references")
	identity := fs.String("identity", "keep", "keep|adopt")
	secrets := fs.String("secrets", "keep", "keep|strip")
	reset2FA := fs.Bool("reset-admin-2fa", false, "reset administrator 2FA (subset of --secrets strip)")
	report := fs.String("report", "", "write a JSON report to this path")
	keepArchive := fs.String("keep-archive", "", "keep the intermediate archive at this path")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if !validProfile(*identity, "keep", "adopt") || !validProfile(*secrets, "keep", "strip") {
		fmt.Fprintln(stderr, "invalid --identity or --secrets value")
		return 2
	}
	if !validBackend(*from) || !validBackend(*to) || *fromDSN == "" || *toDSN == "" {
		fmt.Fprintln(stderr, "usage: dearbaby-server migrate --from sqlite|postgres --from-dsn <dsn> --to sqlite|postgres --to-dsn <dsn>")
		return 2
	}

	ctx := context.Background()
	archivePath := *keepArchive
	if archivePath == "" {
		tmp, err := os.CreateTemp("", "dearbaby-migrate-*.tar.gz")
		if err != nil {
			fmt.Fprintln(stderr, "migrate:", err)
			return 4
		}
		archivePath = tmp.Name()
		if err := tmp.Close(); err != nil {
			_ = os.Remove(archivePath)
			fmt.Fprintln(stderr, "migrate:", err)
			return 4
		}
		// Export refuses to overwrite an existing path; the empty temp file
		// only reserved a unique name.
		if err := os.Remove(archivePath); err != nil {
			fmt.Fprintln(stderr, "migrate:", err)
			return 4
		}
		defer func() { _ = os.Remove(archivePath) }()
	}

	appVersion := config.LoadFromEnv().ServerVersion
	manifest, err := Export(ctx, Options{
		SourceBackend: Backend(*from), SourceDSN: *fromDSN,
		ArchivePath: archivePath, DropMedia: *dropMedia, AppVersion: appVersion,
	})
	if manifest != nil {
		if perr := printManifest(stdout, manifest); perr != nil {
			fmt.Fprintln(stderr, "migrate: write manifest:", perr)
			return 4
		}
	}
	if err != nil {
		return fail(stderr, err)
	}
	// Keep stdout valid JSON for scripts; the progress line is diagnostic.
	fmt.Fprintf(stderr, "exported %d tables / %d rows to %s\n", manifest.Tables, manifest.Rows, archivePath)

	rep, err := Import(ctx, Options{
		TargetBackend: Backend(*to), TargetDSN: *toDSN,
		ArchivePath: archivePath, ReportPath: *report,
		Identity: *identity, Secrets: *secrets, ResetAdmin2FA: *reset2FA,
	})
	// Import may commit and then fail during cleanup; report that work was
	// done before mapping the exit code (§12).
	if rep != nil {
		if perr := printReport(stdout, rep); perr != nil {
			fmt.Fprintf(stderr, "migrate: data committed, but writing the report failed: %v\n", perr)
			return 4
		}
	}
	if err != nil {
		return fail(stderr, err)
	}
	return 0
}

func runExportCLI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("archive export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	from := fs.String("from", "", "source backend: sqlite|postgres")
	dsn := fs.String("dsn", "", "source SQLite path or PostgreSQL DSN")
	out := fs.String("out", "", "archive path (.tar.gz)")
	dropMedia := fs.Bool("drop-media", false, "drop media metadata and clear references")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if !validBackend(*from) || *dsn == "" || *out == "" {
		fmt.Fprintln(stderr, "usage: dearbaby-server archive export --from sqlite|postgres --dsn <dsn> --out <archive.tar.gz>")
		return 2
	}
	manifest, err := Export(context.Background(), Options{
		SourceBackend: Backend(*from), SourceDSN: *dsn, ArchivePath: *out,
		DropMedia: *dropMedia, AppVersion: config.LoadFromEnv().ServerVersion,
	})
	if manifest != nil {
		if perr := printManifest(stdout, manifest); perr != nil {
			fmt.Fprintln(stderr, "archive export: write manifest:", perr)
			return 4
		}
	}
	if err != nil {
		return fail(stderr, err)
	}
	return 0
}

func runImportCLI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("archive import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	to := fs.String("to", "", "target backend: sqlite|postgres")
	dsn := fs.String("dsn", "", "target SQLite path or PostgreSQL DSN")
	in := fs.String("in", "", "archive path (.tar.gz)")
	identity := fs.String("identity", "keep", "keep|adopt")
	secrets := fs.String("secrets", "keep", "keep|strip")
	reset2FA := fs.Bool("reset-admin-2fa", false, "reset administrator 2FA")
	report := fs.String("report", "", "write a JSON report to this path")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if !validBackend(*to) || *dsn == "" || *in == "" {
		fmt.Fprintln(stderr, "usage: dearbaby-server archive import --to sqlite|postgres --dsn <dsn> --in <archive.tar.gz>")
		return 2
	}
	if !validProfile(*identity, "keep", "adopt") || !validProfile(*secrets, "keep", "strip") {
		fmt.Fprintln(stderr, "invalid --identity or --secrets value")
		return 2
	}
	rep, err := Import(context.Background(), Options{
		TargetBackend: Backend(*to), TargetDSN: *dsn, ArchivePath: *in,
		ReportPath: *report, Identity: *identity, Secrets: *secrets, ResetAdmin2FA: *reset2FA,
	})
	if rep != nil {
		if perr := printReport(stdout, rep); perr != nil {
			fmt.Fprintf(stderr, "archive import: data committed, but writing the report failed: %v\n", perr)
			return 4
		}
	}
	if err != nil {
		return fail(stderr, err)
	}
	return 0
}

func printManifest(w io.Writer, manifest *Manifest) error {
	return printJSON(w, manifest)
}

func printReport(w io.Writer, report *Report) error {
	return printJSON(w, report)
}

func printJSON(w io.Writer, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(raw))
	return err
}

func validBackend(b string) bool {
	return b == string(BackendSQLite) || b == string(BackendPostgres)
}

func validProfile(v string, allowed ...string) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

// fail maps an operation error to the design §6 exit codes:
//
//	0 success; 2 usage or archive/schema validation; 3 target not ready
//	(not empty or incompatible); 4 I/O, database, or cleanup error;
//	5 post-import verification failed.
func fail(stderr io.Writer, err error) int {
	fmt.Fprintln(stderr, err)
	switch {
	case errors.Is(err, ErrUsage), errors.Is(err, ErrArchiveInvalid):
		return 2
	case errors.Is(err, ErrTargetNotReady):
		return 3
	case errors.Is(err, ErrVerifyFailed):
		return 5
	default:
		return 4
	}
}
