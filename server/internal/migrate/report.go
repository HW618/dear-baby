package migrate

import (
	"encoding/json"
	"os"
)

type TableReport struct {
	Name     string `json:"name"`
	Archived int64  `json:"archived"`
	Imported int64  `json:"imported"`
	Verified bool   `json:"verified"`
	Skipped  bool   `json:"skipped,omitempty"`
}

type Report struct {
	SourceBackend   Backend          `json:"source_backend"`
	TargetBackend   Backend          `json:"target_backend"`
	Archive         string           `json:"archive"`
	FormatVersion   int              `json:"format_version"`
	SchemaEpoch     int              `json:"schema_epoch"`
	Tables          []TableReport    `json:"tables"`
	Sequences       map[string]int64 `json:"sequences"`
	DroppedTables   []string         `json:"dropped_tables,omitempty"`
	SecretsStripped bool             `json:"secrets_stripped"`
	Identity        string           `json:"identity"`
	Verified        bool             `json:"verified"`
	DurationMS      int64            `json:"duration_ms"`
}

func writeReport(path string, report *Report) error {
	if path == "" {
		return nil
	}
	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0600)
}
