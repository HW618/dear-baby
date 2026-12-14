package migrate

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	ArchiveFormat = "dear-baby-archive"
	FormatVersion = 1
	SchemaEpoch   = 1
)

const (
	maxArchiveEntryBytes = int64(8 << 30)  // 8 GiB
	maxArchiveTotalBytes = int64(32 << 30) // 32 GiB
	maxArchiveEntries    = 128
)

// Manifest is manifest.json.
type Manifest struct {
	Format                      string  `json:"format"`
	FormatVersion               int     `json:"format_version"`
	SchemaEpoch                 int     `json:"schema_epoch"`
	SourceSchemaVersion         string  `json:"source_schema_version"`
	AppVersion                  string  `json:"app_version"`
	SourceBackend               Backend `json:"source_backend"`
	SourceSQLiteVersion         string  `json:"source_sqlite_version,omitempty"`
	ServerID                    string  `json:"server_id"`
	SnapshotAt                  string  `json:"snapshot_at"`
	Tables                      int     `json:"tables"`
	Rows                        int64   `json:"rows"`
	IncludesMedia               bool    `json:"includes_media"`
	IncludesSecretKeys          bool    `json:"includes_secret_keys"`
	ContainsSensitiveCiphertext bool    `json:"contains_sensitive_ciphertext"`
}

type archiveWriter struct {
	path      string
	tmpPath   string
	file      *os.File
	gz        *gzip.Writer
	tw        *tar.Writer
	schema    Schema
	checksums map[string]string
	totalRows int64
	done      bool
}

func createArchive(path string) (*archiveWriter, error) {
	if _, err := os.Stat(path); err == nil {
		return nil, fmt.Errorf("archive %s already exists", path)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".dearbaby-archive-*.tar.gz")
	if err != nil {
		return nil, err
	}
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return nil, err
	}
	gz := gzip.NewWriter(tmp)
	return &archiveWriter{
		path:      path,
		tmpPath:   tmp.Name(),
		file:      tmp,
		gz:        gz,
		tw:        tar.NewWriter(gz),
		checksums: map[string]string{},
	}, nil
}

func (w *archiveWriter) writeTable(t Table, produce func(emit func(map[string]any) error) error) (Table, error) {
	tmp, err := os.CreateTemp(filepath.Dir(w.path), ".dearbaby-table-*.jsonl")
	if err != nil {
		return t, err
	}
	tmpName := tmp.Name()
	defer func() {
		tmp.Close()
		os.Remove(tmpName)
	}()
	hash := sha256.New()
	bw := bufio.NewWriter(tmp)
	enc := json.NewEncoder(io.MultiWriter(bw, hash))
	var count int64
	if err := produce(func(row map[string]any) error {
		if err := enc.Encode(row); err != nil {
			return err
		}
		count++
		return nil
	}); err != nil {
		return t, err
	}
	if err := bw.Flush(); err != nil {
		return t, err
	}
	size, err := tmp.Seek(0, io.SeekCurrent)
	if err != nil {
		return t, err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return t, err
	}
	name := "data/" + t.Name + ".jsonl"
	if err := w.tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: size, ModTime: time.Now()}); err != nil {
		return t, err
	}
	if _, err := io.Copy(w.tw, tmp); err != nil {
		return t, err
	}
	t.RowCount = count
	t.SHA256 = hex.EncodeToString(hash.Sum(nil))
	w.checksums[name] = t.SHA256
	w.totalRows += count
	w.schema.Tables = append(w.schema.Tables, t)
	return t, nil
}

func (w *archiveWriter) writeJSON(name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := w.tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(b)), ModTime: time.Now()}); err != nil {
		return err
	}
	if _, err := w.tw.Write(b); err != nil {
		return err
	}
	w.checksums[name] = sha256Hex(b)
	return nil
}

// finish writes schema.json, sequences.json, manifest.json and finally
// checksums.sha256 (which therefore covers the manifest), then links the temp
// archive into place without overwriting an existing destination.
func (w *archiveWriter) finish(sequences map[string]int64, manifest Manifest) (Manifest, error) {
	manifest.Format = ArchiveFormat
	manifest.FormatVersion = FormatVersion
	manifest.SchemaEpoch = SchemaEpoch
	manifest.Tables = len(w.schema.Tables)
	manifest.Rows = w.totalRows
	if manifest.SnapshotAt == "" {
		manifest.SnapshotAt = time.Now().UTC().Format(timeLayout)
	}
	filled := make(map[string]int64, len(sequenceNames))
	for _, name := range sequenceNames {
		if sequences != nil {
			if v, ok := sequences[name]; ok {
				filled[name] = v
				continue
			}
		}
		filled[name] = 0
	}
	sequences = filled
	if err := w.writeJSON("schema.json", w.schema); err != nil {
		return manifest, err
	}
	if err := w.writeJSON("sequences.json", sequences); err != nil {
		return manifest, err
	}
	if err := w.writeJSON("manifest.json", manifest); err != nil {
		return manifest, err
	}
	names := make([]string, 0, len(w.checksums))
	for name := range w.checksums {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		fmt.Fprintf(&b, "%s  %s\n", w.checksums[name], name)
	}
	raw := []byte(b.String())
	if err := w.tw.WriteHeader(&tar.Header{Name: "checksums.sha256", Mode: 0600, Size: int64(len(raw)), ModTime: time.Now()}); err != nil {
		return manifest, err
	}
	if _, err := w.tw.Write(raw); err != nil {
		return manifest, err
	}
	if err := w.tw.Close(); err != nil {
		return manifest, err
	}
	if err := w.gz.Close(); err != nil {
		return manifest, err
	}
	if err := w.file.Close(); err != nil {
		return manifest, err
	}
	if err := commitArchive(w.tmpPath, w.path); err != nil {
		return Manifest{}, err
	}
	w.done = true
	return manifest, nil
}

// commitArchive publishes tmp at path without overwriting an existing file.
// Hard links are atomic and cheap, but SMB/CIFS, exFAT and some FUSE mounts
// reject them; fall back to an O_EXCL copy there.
func commitArchive(tmp, path string) error {
	err := os.Link(tmp, path)
	if err == nil {
		_ = os.Remove(tmp)
		return nil
	}
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("archive %s already exists", path)
	}
	src, openErr := os.Open(tmp)
	if openErr != nil {
		return openErr
	}
	defer src.Close()
	dst, openErr := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if openErr != nil {
		if errors.Is(openErr, fs.ErrExist) {
			return fmt.Errorf("archive %s already exists", path)
		}
		return openErr
	}
	_, copyErr := io.Copy(dst, src)
	closeErr := dst.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(path)
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	_ = os.Remove(tmp)
	return nil
}

func (w *archiveWriter) abort() {
	if w.done {
		return
	}
	_ = w.tw.Close()
	_ = w.gz.Close()
	_ = w.file.Close()
	_ = os.Remove(w.tmpPath)
}

// Reader is an extracted, checksum-verified archive.
type Reader struct {
	dir       string
	manifest  Manifest
	schema    Schema
	sequences map[string]int64
}

func openArchive(path string) (*Reader, error) {
	dir, err := os.MkdirTemp("", "dearbaby-archive-read-*")
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(dir)
		}
	}()
	if err := extractTarGz(path, dir); err != nil {
		return nil, err
	}
	hashes, err := verifyChecksums(dir)
	if err != nil {
		return nil, err
	}
	var manifest Manifest
	if err := readJSONFile(filepath.Join(dir, "manifest.json"), &manifest); err != nil {
		return nil, fmt.Errorf("%w: manifest.json: %v", ErrArchiveInvalid, err)
	}
	if manifest.Format != ArchiveFormat {
		return nil, fmt.Errorf("%w: format %q", ErrArchiveInvalid, manifest.Format)
	}
	if manifest.FormatVersion != FormatVersion {
		return nil, fmt.Errorf("%w: format_version %d", ErrArchiveInvalid, manifest.FormatVersion)
	}
	if manifest.SchemaEpoch != SchemaEpoch {
		return nil, fmt.Errorf("%w: schema_epoch %d", ErrArchiveInvalid, manifest.SchemaEpoch)
	}
	var schema Schema
	if err := readJSONFile(filepath.Join(dir, "schema.json"), &schema); err != nil {
		return nil, fmt.Errorf("%w: schema.json: %v", ErrArchiveInvalid, err)
	}
	if manifest.Tables != len(schema.Tables) {
		return nil, fmt.Errorf("%w: manifest tables %d, schema has %d", ErrArchiveInvalid, manifest.Tables, len(schema.Tables))
	}
	var sumRows int64
	for _, table := range schema.Tables {
		if table.RowCount < 0 {
			return nil, fmt.Errorf("%w: table %s has negative row_count", ErrArchiveInvalid, table.Name)
		}
		if table.RowCount > math.MaxInt64-sumRows {
			return nil, fmt.Errorf("%w: row_count sum overflow", ErrArchiveInvalid)
		}
		sumRows += table.RowCount
	}
	if manifest.Rows != sumRows {
		return nil, fmt.Errorf("%w: manifest rows %d, schema has %d", ErrArchiveInvalid, manifest.Rows, sumRows)
	}
	required := includedTables(!manifest.IncludesMedia)
	declared := make(map[string]bool, len(schema.Tables))
	for _, table := range schema.Tables {
		if declared[table.Name] {
			return nil, fmt.Errorf("%w: duplicate table %q", ErrArchiveInvalid, table.Name)
		}
		declared[table.Name] = true
		if !required[table.Name] {
			return nil, fmt.Errorf("%w: unexpected table %q", ErrArchiveInvalid, table.Name)
		}
		if len(table.Columns) == 0 {
			return nil, fmt.Errorf("%w: table %q has no columns", ErrArchiveInvalid, table.Name)
		}
		if _, err := os.Stat(filepath.Join(dir, "data", table.Name+".jsonl")); err != nil {
			return nil, fmt.Errorf("%w: missing data file for %s", ErrArchiveInvalid, table.Name)
		}
		if len(table.SHA256) != 64 {
			return nil, fmt.Errorf("%w: table %s has invalid sha256", ErrArchiveInvalid, table.Name)
		}
		if hashes["data/"+table.Name+".jsonl"] != table.SHA256 {
			return nil, fmt.Errorf("%w: schema checksum mismatch for %s", ErrArchiveInvalid, table.Name)
		}
	}
	var missing []string
	for name := range required {
		if !declared[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return nil, fmt.Errorf("%w: archive is missing table %s", ErrArchiveInvalid, missing[0])
	}
	files, err := os.ReadDir(filepath.Join(dir, "data"))
	if err != nil {
		return nil, fmt.Errorf("%w: read data dir: %v", ErrArchiveInvalid, err)
	}
	if len(files) != len(schema.Tables) {
		return nil, fmt.Errorf("%w: %d data files for %d tables", ErrArchiveInvalid, len(files), len(schema.Tables))
	}
	// The declared row_count must match the data file's actual line count;
	// checksums alone cannot catch a schema/data inconsistency.
	for _, table := range schema.Tables {
		lines, err := countJSONLLines(filepath.Join(dir, "data", table.Name+".jsonl"))
		if err != nil {
			return nil, fmt.Errorf("%w: count %s rows: %v", ErrArchiveInvalid, table.Name, err)
		}
		if int64(lines) != table.RowCount {
			return nil, fmt.Errorf("%w: %s has %d JSONL rows, schema row_count %d", ErrArchiveInvalid, table.Name, lines, table.RowCount)
		}
	}
	var sequences map[string]int64
	if err := readJSONFile(filepath.Join(dir, "sequences.json"), &sequences); err != nil {
		return nil, fmt.Errorf("%w: sequences.json: %v", ErrArchiveInvalid, err)
	}
	if sequences == nil {
		return nil, fmt.Errorf("%w: sequences.json missing %s", ErrArchiveInvalid, sequenceNames[0])
	}
	for _, name := range sequenceNames {
		if _, ok := sequences[name]; !ok {
			return nil, fmt.Errorf("%w: sequences.json missing %s", ErrArchiveInvalid, name)
		}
	}
	ok = true
	return &Reader{dir: dir, manifest: manifest, schema: schema, sequences: sequences}, nil
}

func (r *Reader) Close()                      { _ = os.RemoveAll(r.dir) }
func (r *Reader) Manifest() Manifest          { return r.manifest }
func (r *Reader) Schema() Schema              { return r.schema }
func (r *Reader) Sequences() map[string]int64 { return r.sequences }

func (r *Reader) ForEachRow(table string, fn func(map[string]any) error) error {
	var tbl *Table
	for i := range r.schema.Tables {
		if r.schema.Tables[i].Name == table {
			tbl = &r.schema.Tables[i]
			break
		}
	}
	if tbl == nil {
		return fmt.Errorf("%w: unknown table %q", ErrArchiveInvalid, table)
	}
	f, err := os.Open(filepath.Join(r.dir, "data", table+".jsonl"))
	if err != nil {
		return fmt.Errorf("%w: open data file for %s: %v", ErrArchiveInvalid, table, err)
	}
	defer f.Close()
	dec := json.NewDecoder(bufio.NewReader(f))
	dec.UseNumber()
	for {
		var row map[string]any
		if err := dec.Decode(&row); err == io.EOF {
			return nil
		} else if err != nil {
			return fmt.Errorf("%w: decode %s row: %v", ErrArchiveInvalid, table, err)
		}
		if row == nil {
			return fmt.Errorf("%w: null row in %s", ErrArchiveInvalid, table)
		}
		for _, col := range tbl.Columns {
			if _, ok := row[col.Name]; !ok {
				return fmt.Errorf("%w: %s row missing column %s", ErrArchiveInvalid, table, col.Name)
			}
		}
		if err := fn(row); err != nil {
			return err
		}
	}
}

func extractTarGz(path, dir string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("%w: open archive: %v", ErrArchiveInvalid, err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("%w: gzip: %v", ErrArchiveInvalid, err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var total int64
	entries := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%w: read tar: %v", ErrArchiveInvalid, err)
		}
		entries++
		if entries > maxArchiveEntries {
			return fmt.Errorf("%w: archive has more than %d entries", ErrArchiveInvalid, maxArchiveEntries)
		}
		if !validArchiveEntry(hdr.Name) {
			return fmt.Errorf("%w: unexpected entry %q", ErrArchiveInvalid, hdr.Name)
		}
		if hdr.Typeflag != tar.TypeReg {
			return fmt.Errorf("%w: entry %q is not a regular file", ErrArchiveInvalid, hdr.Name)
		}
		if hdr.Size < 0 {
			return fmt.Errorf("%w: entry %q has negative size", ErrArchiveInvalid, hdr.Name)
		}
		if hdr.Size > maxArchiveEntryBytes {
			return fmt.Errorf("%w: entry %q exceeds size limit", ErrArchiveInvalid, hdr.Name)
		}
		total += hdr.Size
		if total > maxArchiveTotalBytes {
			return fmt.Errorf("%w: archive exceeds size limit", ErrArchiveInvalid)
		}
		target := filepath.Join(dir, filepath.FromSlash(hdr.Name))
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return fmt.Errorf("%w: create %s: %v", ErrArchiveInvalid, target, err)
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			return fmt.Errorf("%w: create %s: %v", ErrArchiveInvalid, target, err)
		}
		if _, err := io.Copy(out, tr); err != nil {
			out.Close()
			return fmt.Errorf("%w: read %s: %v", ErrArchiveInvalid, hdr.Name, err)
		}
		if err := out.Close(); err != nil {
			return fmt.Errorf("%w: write %s: %v", ErrArchiveInvalid, hdr.Name, err)
		}
	}
}

func validArchiveEntry(name string) bool {
	switch name {
	case "manifest.json", "schema.json", "sequences.json", "checksums.sha256":
		return true
	}
	if !strings.HasPrefix(name, "data/") || !strings.HasSuffix(name, ".jsonl") {
		return false
	}
	base := strings.TrimSuffix(strings.TrimPrefix(name, "data/"), ".jsonl")
	return base != "" && !strings.ContainsAny(base, `/\`) && base == filepath.Base(base)
}

// validChecksumPath admits only the fixed metadata files and flat
// data/<base>.jsonl entries. Anything else (absolute paths, traversal, nested
// names) would let a hostile checksums file read or hash files outside dir.
func validChecksumPath(name string) bool {
	switch name {
	case "manifest.json", "schema.json", "sequences.json":
		return true
	}
	if !strings.HasPrefix(name, "data/") || !strings.HasSuffix(name, ".jsonl") {
		return false
	}
	base := strings.TrimSuffix(strings.TrimPrefix(name, "data/"), ".jsonl")
	return base != "" && !strings.ContainsAny(base, `/\`) && base == filepath.Base(base)
}

func verifyChecksums(dir string) (map[string]string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "checksums.sha256"))
	if err != nil {
		return nil, fmt.Errorf("%w: read checksums: %v", ErrArchiveInvalid, err)
	}
	hashes := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "  ", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("%w: bad checksum line %q", ErrArchiveInvalid, line)
		}
		name := parts[1]
		if !validChecksumPath(name) {
			return nil, fmt.Errorf("%w: unsafe checksum path %q", ErrArchiveInvalid, name)
		}
		if _, dup := hashes[name]; dup {
			return nil, fmt.Errorf("%w: duplicate checksum path %q", ErrArchiveInvalid, name)
		}
		got, err := fileSHA256(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return nil, fmt.Errorf("%w: hash %s: %v", ErrArchiveInvalid, name, err)
		}
		if got != parts[0] {
			return nil, fmt.Errorf("%w: checksum mismatch for %s", ErrArchiveInvalid, name)
		}
		hashes[name] = parts[0]
	}
	for _, required := range []string{"manifest.json", "schema.json", "sequences.json"} {
		if _, ok := hashes[required]; !ok {
			return nil, fmt.Errorf("%w: %s missing checksum", ErrArchiveInvalid, required)
		}
	}
	entries, err := os.ReadDir(filepath.Join(dir, "data"))
	if err != nil {
		return nil, fmt.Errorf("%w: read data dir: %v", ErrArchiveInvalid, err)
	}
	for _, entry := range entries {
		name := "data/" + entry.Name()
		if strings.HasSuffix(entry.Name(), ".jsonl") {
			if _, ok := hashes[name]; !ok {
				return nil, fmt.Errorf("%w: %s missing checksum", ErrArchiveInvalid, name)
			}
		}
	}
	return hashes, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// countJSONLLines counts newline-terminated JSON objects in a data file.
// encoding/json escapes embedded newlines, so each archived row ends with
// exactly one literal newline byte.
func countJSONLLines(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	count := 0
	buf := make([]byte, 64*1024)
	for {
		n, err := f.Read(buf)
		for i := 0; i < n; i++ {
			if buf[i] == '\n' {
				count++
			}
		}
		if err == io.EOF {
			return count, nil
		}
		if err != nil {
			return 0, err
		}
	}
}

func readJSONFile(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}
