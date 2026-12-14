package migrate

import "errors"

// Exit-code-bearing errors.
var (
	ErrArchiveInvalid = errors.New("archive invalid")
	ErrTargetNotReady = errors.New("target not ready")
	ErrVerifyFailed   = errors.New("verification failed")
	ErrUsage          = errors.New("usage error")
)

// Options configures Export, Import, or Migrate.
type Options struct {
	SourceBackend Backend
	SourceDSN     string
	TargetBackend Backend
	TargetDSN     string
	ArchivePath   string
	ReportPath    string
	AppVersion    string
	DropMedia     bool
	Identity      string // keep (default) | adopt
	Secrets       string // keep (default) | strip
	ResetAdmin2FA bool
	BatchSize     int
}
