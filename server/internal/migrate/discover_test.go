package migrate

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/HW618/dear-baby/server/internal/repo"
)

func openTestSQLite(t *testing.T) (*db, context.Context) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "dearbaby.db")
	pool, err := repo.OpenSQLite(ctx, repo.SQLiteConfig{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return &db{backend: BackendSQLite, dsn: path, pool: pool}, ctx
}

func TestDiscoverSQLiteCoversLogicalSchema(t *testing.T) {
	d, ctx := openTestSQLite(t)
	infos, err := discover(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != len(tableSet) {
		t.Fatalf("discovered=%d, want %d", len(infos), len(tableSet))
	}
	byName := map[string]tableInfo{}
	for _, ti := range infos {
		byName[ti.Name] = ti
		if !tableSet[ti.Name] {
			t.Fatalf("unknown table %s", ti.Name)
		}
	}
	for _, name := range []string{"families", "care_records", "baby_album_items"} {
		if _, ok := byName[name]; !ok {
			t.Fatalf("missing %s", name)
		}
	}
	care := byName["care_records"].Table
	for _, tc := range []struct {
		col  string
		kind ColumnKind
	}{
		{"tags", KindJSONArray},
		{"detail_payload", KindJSON},
		{"is_deleted", KindBool},
		{"start_time", KindTimestamp},
	} {
		c, ok := care.Column(tc.col)
		if !ok || c.Kind != tc.kind {
			t.Fatalf("%s kind = %q (ok=%v), want %q", tc.col, c.Kind, ok, tc.kind)
		}
	}
	baby := byName["babies"].Table
	if c, _ := baby.Column("birthday"); c.Kind != KindDate {
		t.Fatalf("birthday kind = %q", c.Kind)
	}
	if got := byName["babies"].PrimaryKey; len(got) != 1 || got[0] != "id" {
		t.Fatalf("babies pk = %#v", got)
	}
	if c, ok := byName["vaccine_records"].Table.Column("actual_date"); !ok || c.Kind != KindDate {
		t.Fatalf("vaccine_records.actual_date kind = %q (ok=%v), want date", c.Kind, ok)
	}
}

func TestScanRowsProducesCanonicalValues(t *testing.T) {
	d, ctx := openTestSQLite(t)
	if _, err := d.Exec(ctx, `INSERT INTO families (id, family_code, name, super_admin_email) VALUES ('11111111-1111-4111-8111-111111111111', '100001', '家', 'a@example.com')`); err != nil {
		t.Fatal(err)
	}
	infos, err := discover(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	var families Table
	for _, ti := range infos {
		if ti.Name == "families" {
			families = ti.Table
		}
	}
	var got map[string]any
	if err := scanRows(ctx, d, d.backend, families, func(row map[string]any) error {
		got = row
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got["id"] != "11111111-1111-4111-8111-111111111111" {
		t.Fatalf("id = %v", got["id"])
	}
	if got["family_code"] != "100001" {
		t.Fatalf("family_code = %v", got["family_code"])
	}
	if v, ok := got["city"]; !ok || v != nil {
		t.Fatalf("city = %#v, want SQL NULL", v)
	}
}

func TestScanRowsNormalizesTimestamp(t *testing.T) {
	d, ctx := openTestSQLite(t)
	if _, err := d.Exec(ctx, `INSERT INTO app_flags (key, value) VALUES ('k', 'v')`); err != nil {
		t.Fatal(err)
	}
	infos, err := discover(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	var flags Table
	for _, ti := range infos {
		if ti.Name == "app_flags" {
			flags = ti.Table
		}
	}
	var got map[string]any
	if err := scanRows(ctx, d, d.backend, flags, func(row map[string]any) error {
		got = row
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ts, ok := got["updated_at"].(string)
	if !ok {
		t.Fatalf("updated_at = %#v, want string", got["updated_at"])
	}
	if _, err := time.Parse(timeLayout, ts); err != nil {
		t.Fatalf("updated_at %q is not canonical: %v", ts, err)
	}
	if len(ts) != len("2006-01-02T15:04:05.000Z") {
		t.Fatalf("updated_at %q must use millisecond precision", ts)
	}
	if got["key"] != "k" || got["value"] != "v" {
		t.Fatalf("row = %#v", got)
	}
}
