package migrate

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// writeRemainingRequiredTables writes empty data files for every table an
// archive without media must contain, except families (already written).
func writeRemainingRequiredTables(t *testing.T, w *archiveWriter) {
	t.Helper()
	names := make([]string, 0, len(includedTables(true)))
	for name := range includedTables(true) {
		if name != "families" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		table := Table{Name: name, PrimaryKey: []string{"id"}, Columns: []Column{{Name: "id", Kind: KindText}}}
		if _, err := w.writeTable(table, func(emit func(map[string]any) error) error { return nil }); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
}

func findTable(schema Schema, name string) (Table, bool) {
	for _, table := range schema.Tables {
		if table.Name == name {
			return table, true
		}
	}
	return Table{}, false
}

func TestArchiveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.tar.gz")
	w, err := createArchive(path)
	if err != nil {
		t.Fatal(err)
	}
	t1 := Table{Name: "families", PrimaryKey: []string{"id"}, Columns: []Column{
		{Name: "id", Kind: KindUUID},
		{Name: "name", Kind: KindText},
	}}
	t1, err = w.writeTable(t1, func(emit func(map[string]any) error) error {
		return emit(map[string]any{"id": "11111111-1111-4111-8111-111111111111", "name": "家"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if t1.RowCount != 1 || t1.SHA256 == "" {
		t.Fatalf("table meta = %#v", t1)
	}
	writeRemainingRequiredTables(t, w)
	if _, err := w.finish(map[string]int64{"family_code_seq": 42}, Manifest{ServerID: "srv_x"}); err != nil {
		t.Fatal(err)
	}

	r, err := openArchive(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.Manifest().Format != ArchiveFormat || r.Manifest().SchemaEpoch != SchemaEpoch {
		t.Fatalf("manifest = %#v", r.Manifest())
	}
	if r.Sequences()["family_code_seq"] != 42 {
		t.Fatalf("sequences = %#v", r.Sequences())
	}
	if got, want := len(r.Schema().Tables), len(includedTables(true)); got != want {
		t.Fatalf("tables = %d, want %d", got, want)
	}
	if table, ok := findTable(r.Schema(), "families"); !ok || table.RowCount != 1 {
		t.Fatalf("families meta = %#v, ok=%v", table, ok)
	}
	var rows []map[string]any
	if err := r.ForEachRow("families", func(row map[string]any) error {
		rows = append(rows, row)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["name"] != "家" {
		t.Fatalf("rows = %#v", rows)
	}
}

func TestArchiveRejectsTamperedData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.tar.gz")
	w, err := createArchive(path)
	if err != nil {
		t.Fatal(err)
	}
	table := Table{Name: "families", PrimaryKey: []string{"id"}, Columns: []Column{{Name: "id", Kind: KindText}}}
	if _, err := w.writeTable(table, func(emit func(map[string]any) error) error {
		return emit(map[string]any{"id": "x"})
	}); err != nil {
		t.Fatal(err)
	}
	writeRemainingRequiredTables(t, w)
	if _, err := w.finish(nil, Manifest{}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "extract")
	if err := extractTarGz(path, dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data", "families.jsonl"), []byte(`{"id":"y"}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	repacked := filepath.Join(t.TempDir(), "repacked.tar.gz")
	repack(t, dir, repacked)
	if _, err := openArchive(repacked); !errors.Is(err, ErrArchiveInvalid) {
		t.Fatalf("err = %v, want ErrArchiveInvalid", err)
	}
}

func TestVerifyChecksumsRejectsUnsafePath(t *testing.T) {
	paths := []string{
		"../../../../etc/hostname",
		"/etc/passwd",
		"data/../x.jsonl",
		"data//etc/x.jsonl",
		"data/x/y.jsonl",
		`data/\x.jsonl`,
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.MkdirAll(filepath.Join(dir, "data"), 0700); err != nil {
				t.Fatal(err)
			}
			line := strings.Repeat("0", 64) + "  " + path + "\n"
			if err := os.WriteFile(filepath.Join(dir, "checksums.sha256"), []byte(line), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := verifyChecksums(dir)
			if err == nil || !errors.Is(err, ErrArchiveInvalid) || !strings.Contains(err.Error(), "unsafe checksum path") {
				t.Fatalf("err = %v, want ErrArchiveInvalid with unsafe checksum path", err)
			}
		})
	}
}

func TestVerifyChecksumsRejectsDuplicatePath(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0700); err != nil {
		t.Fatal(err)
	}
	content := []byte(`{"id":"x"}` + "\n")
	if err := os.WriteFile(filepath.Join(dir, "data", "families.jsonl"), content, 0600); err != nil {
		t.Fatal(err)
	}
	line := sha256Hex(content) + "  data/families.jsonl\n"
	if err := os.WriteFile(filepath.Join(dir, "checksums.sha256"), []byte(line+line), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyChecksums(dir); err == nil || !errors.Is(err, ErrArchiveInvalid) || !strings.Contains(err.Error(), "duplicate checksum path") {
		t.Fatalf("err = %v, want ErrArchiveInvalid with duplicate checksum path", err)
	}
}

func TestOpenArchiveRejectsNegativeRowCount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.tar.gz")
	w, err := createArchive(path)
	if err != nil {
		t.Fatal(err)
	}
	table := Table{Name: "families", PrimaryKey: []string{"id"}, Columns: []Column{{Name: "id", Kind: KindText}}}
	if _, err := w.writeTable(table, func(emit func(map[string]any) error) error {
		return emit(map[string]any{"id": "x"})
	}); err != nil {
		t.Fatal(err)
	}
	writeRemainingRequiredTables(t, w)
	if _, err := w.finish(nil, Manifest{}); err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(t.TempDir(), "extract")
	if err := extractTarGz(path, dir); err != nil {
		t.Fatal(err)
	}
	var schema Schema
	if err := readJSONFile(filepath.Join(dir, "schema.json"), &schema); err != nil {
		t.Fatal(err)
	}
	schema.Tables[0].RowCount = -1
	raw, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "schema.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	rewriteChecksums(t, dir)
	repacked := filepath.Join(t.TempDir(), "negative.tar.gz")
	repack(t, dir, repacked)
	if _, err := openArchive(repacked); err == nil || !errors.Is(err, ErrArchiveInvalid) || !strings.Contains(err.Error(), "negative row_count") {
		t.Fatalf("err = %v, want ErrArchiveInvalid with negative row_count", err)
	}
}

func TestArchiveRejectsMissingSequence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.tar.gz")
	w, err := createArchive(path)
	if err != nil {
		t.Fatal(err)
	}
	table := Table{Name: "families", PrimaryKey: []string{"id"}, Columns: []Column{{Name: "id", Kind: KindText}}}
	if _, err := w.writeTable(table, func(emit func(map[string]any) error) error {
		return emit(map[string]any{"id": "x"})
	}); err != nil {
		t.Fatal(err)
	}
	writeRemainingRequiredTables(t, w)
	if _, err := w.finish(nil, Manifest{}); err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(t.TempDir(), "extract")
	if err := extractTarGz(path, dir); err != nil {
		t.Fatal(err)
	}
	// Drop one required sequence key so openArchive rejects the archive.
	partial := map[string]int64{}
	for _, name := range sequenceNames {
		if name == "pwd_reset_no_seq" {
			continue
		}
		partial[name] = 0
	}
	raw, err := json.MarshalIndent(partial, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sequences.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	rewriteChecksums(t, dir)
	repacked := filepath.Join(t.TempDir(), "missing-seq.tar.gz")
	repack(t, dir, repacked)
	_, err = openArchive(repacked)
	if err == nil || !errors.Is(err, ErrArchiveInvalid) || !strings.Contains(err.Error(), "sequences.json missing pwd_reset_no_seq") {
		t.Fatalf("err = %v, want ErrArchiveInvalid with sequences.json missing pwd_reset_no_seq", err)
	}
}

func TestOpenArchiveRejectsMissingTables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.tar.gz")
	w, err := createArchive(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.writeTable(Table{Name: "families", PrimaryKey: []string{"id"}, Columns: []Column{{Name: "id", Kind: KindText}}}, func(emit func(map[string]any) error) error {
		return emit(map[string]any{"id": "x"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.finish(nil, Manifest{}); err != nil {
		t.Fatal(err)
	}
	if _, err := openArchive(path); !errors.Is(err, ErrArchiveInvalid) {
		t.Fatalf("err = %v, want ErrArchiveInvalid", err)
	}
}

func TestForEachRowRejectsNullRow(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data", "families.jsonl"), []byte("null\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r := &Reader{dir: dir, schema: Schema{Tables: []Table{{Name: "families", Columns: []Column{{Name: "id", Kind: KindText}}}}}}
	if err := r.ForEachRow("families", func(map[string]any) error { return nil }); !errors.Is(err, ErrArchiveInvalid) {
		t.Fatalf("err = %v, want ErrArchiveInvalid", err)
	}
}

func rewriteChecksums(t *testing.T, dir string) {
	t.Helper()
	var names []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "checksums.sha256" {
			return nil
		}
		names = append(names, rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		h, err := fileSHA256(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "%s  %s\n", h, name)
	}
	if err := os.WriteFile(filepath.Join(dir, "checksums.sha256"), []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
}

func repack(t *testing.T, dir, out string) {
	t.Helper()
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Name: filepath.ToSlash(rel), Mode: 0600, Size: info.Size(), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		defer src.Close()
		_, err = io.Copy(tw, src)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
