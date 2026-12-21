package migrate

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

func TestIncludedTablesDefaultCounts(t *testing.T) {
	got := includedTables(false)
	if len(got) != 40 {
		t.Fatalf("included=%d, want 40", len(got))
	}
	for _, name := range []string{"schema_migrations", "ephemeral_kv", "sequences"} {
		if got[name] {
			t.Fatalf("%s must be excluded", name)
		}
	}
	if !got["families"] || !got["app_meta"] {
		t.Fatal("families and app_meta must be included")
	}
}

func TestIncludedTablesDropMedia(t *testing.T) {
	got := includedTables(true)
	for _, name := range []string{"storage_objects", "baby_album_items", "care_record_photos", "diary_entry_photos", "feedback_screenshots", "health_document_files", "upload_sessions"} {
		if got[name] {
			t.Fatalf("%s must be dropped", name)
		}
	}
	if len(got) != 33 {
		t.Fatalf("included=%d, want 33", len(got))
	}
}

func TestSortTablesHonoursForeignKeys(t *testing.T) {
	infos := []tableInfo{
		{Table: Table{Name: "babies"}, Refs: []string{"families", "z_parent"}},
		{Table: Table{Name: "families"}},
		{Table: Table{Name: "members"}, Refs: []string{"families"}},
		{Table: Table{Name: "z_parent"}},
	}
	include := map[string]bool{"babies": true, "families": true, "members": true, "z_parent": true}
	order, err := sortTables(infos, include)
	if err != nil {
		t.Fatal(err)
	}
	if len(order) != 4 {
		t.Fatalf("order=%d tables, want 4", len(order))
	}
	pos := map[string]int{}
	for i, table := range order {
		pos[table.Name] = i
	}
	for _, edge := range [][2]string{{"families", "members"}, {"families", "babies"}, {"z_parent", "babies"}} {
		parent, child := edge[0], edge[1]
		if pos[parent] > pos[child] {
			t.Fatalf("%s must precede %s: %#v", parent, child, pos)
		}
	}
}

func TestSortTablesRejectsCycle(t *testing.T) {
	infos := []tableInfo{
		{Table: Table{Name: "cyc_a"}, Refs: []string{"cyc_b"}},
		{Table: Table{Name: "cyc_b"}, Refs: []string{"cyc_a"}},
	}
	_, err := sortTables(infos, map[string]bool{"cyc_a": true, "cyc_b": true})
	if err == nil {
		t.Fatal("expected cycle error")
	}
	if !strings.Contains(err.Error(), "cyc_a, cyc_b") {
		t.Fatalf("cycle error must list cyc_a, cyc_b: %v", err)
	}
}

func TestSortTablesIgnoresSelfDuplicateAndUnincludedRefs(t *testing.T) {
	infos := []tableInfo{
		{Table: Table{Name: "a"}, Refs: []string{"a", "b", "b", "outside"}},
		{Table: Table{Name: "b"}},
	}
	order, err := sortTables(infos, map[string]bool{"a": true, "b": true})
	if err != nil {
		t.Fatal(err)
	}
	if len(order) != 2 || order[0].Name != "b" || order[1].Name != "a" {
		t.Fatalf("order=%v", order)
	}
}

func TestSortTablesRejectsDuplicateTable(t *testing.T) {
	infos := []tableInfo{{Table: Table{Name: "a"}}, {Table: Table{Name: "a"}}}
	if _, err := sortTables(infos, map[string]bool{"a": true}); err == nil {
		t.Fatal("expected duplicate table error")
	}
}

func TestDateAndJSONOverrides(t *testing.T) {
	wantDates := map[string]map[string]ColumnKind{
		"babies":                {"birthday": KindDate, "expected_birthday": KindDate},
		"vaccine_records":       {"scheduled_date": KindDate, "actual_date": KindDate},
		"growth_diary_entries":  {"entry_date": KindDate},
		"health_documents":      {"document_date": KindDate},
		"audit_logs":            {"target_id": KindText},
		"ops_requests":          {"target_id": KindText},
		"member_oauth_bindings": {"app_id": KindText, "open_id": KindText, "union_id": KindText},
	}
	if !reflect.DeepEqual(kindOverrides, wantDates) {
		t.Fatalf("kindOverrides = %#v", kindOverrides)
	}
	wantJSON := map[string]map[string]ColumnKind{
		"care_records":         {"detail_payload": KindJSON, "tags": KindJSONArray},
		"vaccine_catalog":      {"dose_schedule_months": KindJSON},
		"vaccine_records":      {"detail_payload": KindJSON},
		"platform_settings":    {"value": KindJSON},
		"audit_logs":           {"metadata": KindJSON},
		"baby_album_items":     {"tags": KindJSONArray},
		"growth_diary_entries": {"album_refs": KindJSONArray},
	}
	if !reflect.DeepEqual(jsonColumns, wantJSON) {
		t.Fatalf("jsonColumns = %#v", jsonColumns)
	}
	if !reflect.DeepEqual(sequenceNames, []string{"family_code_seq", "feedback_ticket_no_seq", "reg_invite_no_seq", "pwd_reset_no_seq"}) {
		t.Fatalf("sequence names = %#v", sequenceNames)
	}
}

func TestTableSetsAreConsistent(t *testing.T) {
	for name := range excludedTables {
		if !tableSet[name] {
			t.Fatalf("excluded table %s is not in tableSet", name)
		}
	}
	for name := range dropMediaTables {
		if !tableSet[name] {
			t.Fatalf("drop-media table %s is not in tableSet", name)
		}
	}
	for name := range seedTables {
		if !tableSet[name] || excludedTables[name] || dropMediaTables[name] {
			t.Fatalf("seed table %s is not a copyable table", name)
		}
	}
	if got, want := len(includedTables(false))+len(excludedTables), len(tableSet); got != want {
		t.Fatalf("included+excluded=%d, want %d", got, want)
	}
}

// TestBoolColumnsMatchSQLiteSchema pins every boolColumns entry to a real SQLite
// column discovered as KindBool, and keeps non-boolean INTEGER columns as int.
func TestBoolColumnsMatchSQLiteSchema(t *testing.T) {
	d, ctx := openTestSQLite(t)
	infos, err := discover(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	columns := make(map[string]map[string]Column, len(infos))
	for _, ti := range infos {
		byCol := make(map[string]Column, len(ti.Columns))
		for _, c := range ti.Columns {
			byCol[c.Name] = c
		}
		columns[ti.Name] = byCol
	}

	for table, cols := range boolColumns {
		if !tableSet[table] {
			t.Fatalf("boolColumns table %q is not in tableSet", table)
		}
		tableCols, ok := columns[table]
		if !ok {
			t.Fatalf("boolColumns table %q is not a real table", table)
		}
		for col := range cols {
			c, ok := tableCols[col]
			if !ok {
				t.Fatalf("boolColumns entry %s.%s is not a real column", table, col)
			}
			if c.Kind != KindBool {
				t.Fatalf("sqliteKind(%s.%s) = %q, want %q", table, col, c.Kind, KindBool)
			}
		}
	}

	// A non-listed INTEGER column must keep KindInt.
	if got := columns["care_records"]["detail_schema_version"].Kind; got != KindInt {
		t.Fatalf("care_records.detail_schema_version kind = %q, want %q", got, KindInt)
	}
	if got := sqliteKind("care_records", "version", "INTEGER"); got != KindInt {
		t.Fatalf("sqliteKind(care_records.version) = %q, want %q", got, KindInt)
	}
}

func TestSQLiteKindPinsUUIDColumns(t *testing.T) {
	if got := sqliteKind("families", "id", "TEXT"); got != KindUUID {
		t.Fatalf("families.id = %q, want %q", got, KindUUID)
	}
	if got := sqliteKind("care_records", "family_id", "TEXT"); got != KindUUID {
		t.Fatalf("care_records.family_id = %q, want %q", got, KindUUID)
	}
	if got := sqliteKind("care_records", "version", "INTEGER"); got != KindInt {
		t.Fatalf("care_records.version = %q, want %q", got, KindInt)
	}
	if got := sqliteKind("audit_logs", "target_id", "TEXT"); got != KindText {
		t.Fatalf("audit_logs.target_id = %q, want %q", got, KindText)
	}
	// jsonColumns wins over the id/_id UUID pin (album_refs ends with _refs).
	if got := sqliteKind("growth_diary_entries", "album_refs", "TEXT"); got != KindJSONArray {
		t.Fatalf("album_refs = %q, want %q", got, KindJSONArray)
	}
}

// TestBoolColumnsMatchPostgresMigrations parses every CREATE TABLE and ALTER
// TABLE ... ADD COLUMN statement in server/migrations/*.up.sql and verifies
// that boolColumns matches the set of BOOLEAN columns in PostgreSQL exactly.
func TestBoolColumnsMatchPostgresMigrations(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "migrations", "*.up.sql"))
	if err != nil {
		t.Fatalf("glob migrations: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("no *.up.sql migration files found")
	}
	sort.Strings(files)

	reCreate := regexp.MustCompile(`(?is)CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?(?:"?([a-z_][a-z0-9_]*)"?\.)?"?([a-z_][a-z0-9_]*)"?\s*\((.*?)\)\s*;`)
	reColBool := regexp.MustCompile(`(?im)^\s*"?([a-z_][a-z0-9_]*)"?\s+BOOLEAN\b`)
	reAlter := regexp.MustCompile(`(?is)ALTER\s+TABLE\s+(?:IF\s+EXISTS\s+)?(?:"?([a-z_][a-z0-9_]*)"?\.)?"?([a-z_][a-z0-9_]*)"?\s+(.*?);`)
	reAddBool := regexp.MustCompile(`(?i)ADD\s+COLUMN\s+(?:IF\s+NOT\s+EXISTS\s+)?"?([a-z_][a-z0-9_]*)"?\s+BOOLEAN\b`)

	pgBools := make(map[string]map[string]bool)
	add := func(table, col string) {
		table = strings.ToLower(table)
		col = strings.ToLower(col)
		if excludedTables[table] {
			return
		}
		if pgBools[table] == nil {
			pgBools[table] = make(map[string]bool)
		}
		pgBools[table][col] = true
	}

	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		sqlText := string(raw)
		for _, m := range reCreate.FindAllStringSubmatch(sqlText, -1) {
			table, body := m[2], m[3]
			for _, cm := range reColBool.FindAllStringSubmatch(body, -1) {
				add(table, cm[1])
			}
		}
		for _, m := range reAlter.FindAllStringSubmatch(sqlText, -1) {
			table, body := m[2], m[3]
			for _, am := range reAddBool.FindAllStringSubmatch(body, -1) {
				add(table, am[1])
			}
		}
	}

	if !reflect.DeepEqual(boolColumns, pgBools) {
		t.Fatalf("boolColumns drifted from PostgreSQL migrations:\nboolColumns = %#v\npgBools     = %#v", boolColumns, pgBools)
	}
}
