# PG ↔ SQLite 双向离线迁移 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 提供引擎中立的逻辑归档 `archive export|import` 与一条命令的 `migrate`，稳定支持 PostgreSQL ↔ SQLite 四种组合的离线整库迁移。

**Architecture:** 导出器把任一引擎读取为 canonical JSON 行（时间统一 UTC 毫秒），写入 `manifest.json` + `schema.json` + `sequences.json` + `data/<table>.jsonl` + `checksums.sha256` 的 gzip tar；导入器按目标外键拓扑序在单事务内写入，再用同一 canonical 视图复算 SHA-256 校验。`--drop-media` 在导出期丢弃媒体元数据并清理引用；`--identity`/`--secrets` 在导入期处理新服务器身份与密文。

**Tech Stack:** Go 1.x, `repo.OpenSQLite`（modernc.org/sqlite）, `repo.NewPostgres`（pgx v5）, `setup.RunPostgresMigrations`, 标准库 `archive/tar`、`compress/gzip`、`encoding/json`、`crypto/sha256`。

设计依据：[2026-12-14-pg-sqlite-bidirectional-migration-design.md](../specs/2026-12-14-pg-sqlite-bidirectional-migration-design.md)。所有提交步骤仅在用户明确授权后执行（仓库 `AGENTS.md` §6.1、§9.3）。

---

## 文件结构

| 文件 | 职责 |
| :--- | :--- |
| `server/internal/migrate/kind.go` | `Backend`、`ColumnKind`、`Column`、`Table`、`Schema` |
| `server/internal/migrate/tables.go` | 表集合、排除表、种子表、JSON/日期列登记、拓扑排序 |
| `server/internal/migrate/values.go` | canonical 值规范化与目标参数编码 |
| `server/internal/migrate/discover.go` | SQLite / PostgreSQL schema 内省 |
| `server/internal/migrate/scan.go` | 统一 canonical 行读取（源导出与目标复算共用） |
| `server/internal/migrate/archive.go` | 归档写、读、校验和验证 |
| `server/internal/migrate/sequences.go` | 四个运行序列的读取与写回 |
| `server/internal/migrate/export.go` | `Export` 编排、`--drop-media` 清洗 |
| `server/internal/migrate/import.go` | `Import` 编排、空目标/事务/校验/报告 |
| `server/internal/migrate/profiles.go` | `--secrets strip`、`--reset-admin-2fa` |
| `server/internal/migrate/report.go` | 报告结构与写盘 |
| `server/internal/migrate/cli.go` | `archive export|import`、`migrate` 子命令 |
| `server/cmd/server/main.go` | 注册 `archive` 与 `migrate` 子命令 |

---

### Task 1: canonical 类型与值规范化

**Files:**
- Create: `server/internal/migrate/kind.go`
- Create: `server/internal/migrate/values.go`
- Test: `server/internal/migrate/values_test.go`

- [ ] **Step 1: 写失败测试**

```go
package migrate

import (
	"encoding/json"
	"testing"
	"time"
)

func TestNormalizeTimestampTruncatesToMillisecondsUTC(t *testing.T) {
	in := time.Date(2026, 6, 3, 1, 2, 3, 456789000, time.FixedZone("CST", 8*3600))
	got, err := normalizeValue(KindTimestamp, in)
	if err != nil {
		t.Fatal(err)
	}
	if got != "2026-06-02T17:02:03.456Z" {
		t.Fatalf("got %v", got)
	}
}

func TestNormalizeDateFromText(t *testing.T) {
	got, err := normalizeValue(KindDate, "2026-06-01")
	if err != nil {
		t.Fatal(err)
	}
	if got != "2026-06-01" {
		t.Fatalf("got %v", got)
	}
}

func TestNormalizeBoolFromSQLiteInteger(t *testing.T) {
	got, err := normalizeValue(KindBool, int64(1))
	if err != nil {
		t.Fatal(err)
	}
	if got != true {
		t.Fatalf("got %v", got)
	}
}

func TestNormalizeJSONParsesTextAndKeepsNumbers(t *testing.T) {
	got, err := normalizeValue(KindJSON, `{"amount_ml":120}`)
	if err != nil {
		t.Fatal(err)
	}
	m := got.(map[string]any)
	if n, ok := m["amount_ml"].(json.Number); !ok || n.String() != "120" {
		t.Fatalf("got %#v", m["amount_ml"])
	}
}

func TestNormalizeJSONArrayRejectsObject(t *testing.T) {
	if _, err := normalizeValue(KindJSONArray, `{"a":1}`); err == nil {
		t.Fatal("expected error")
	}
}

func TestEncodeSQLiteTimestampAsFixedText(t *testing.T) {
	got, err := encodeValue(BackendSQLite, KindTimestamp, "", "2026-06-03T01:02:03.456Z")
	if err != nil {
		t.Fatal(err)
	}
	if got != "2026-06-03T01:02:03.456Z" {
		t.Fatalf("got %v", got)
	}
}

func TestEncodePostgresDateAsTime(t *testing.T) {
	got, err := encodeValue(BackendPostgres, KindDate, "", "2026-06-01")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got.(time.Time); !ok {
		t.Fatalf("got %T", got)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd server && go test ./internal/migrate/ -run 'TestNormalize|TestEncode' -v`
Expected: FAIL — `undefined: normalizeValue` / `undefined: KindTimestamp`.

- [ ] **Step 3: 写 `kind.go`**

```go
package migrate

// Backend identifies a database engine.
type Backend string

const (
	BackendSQLite   Backend = "sqlite"
	BackendPostgres Backend = "postgres"
)

// ColumnKind is the engine-neutral canonical type of a column.
type ColumnKind string

const (
	KindUUID      ColumnKind = "uuid"
	KindString    ColumnKind = "string"
	KindText      ColumnKind = "text"
	KindTimestamp ColumnKind = "timestamp"
	KindDate      ColumnKind = "date"
	KindBool      ColumnKind = "bool"
	KindInt       ColumnKind = "int"
	KindFloat     ColumnKind = "float"
	KindJSON      ColumnKind = "json"
	KindJSONArray ColumnKind = "json_array"
	KindInet      ColumnKind = "inet"
	KindBytes     ColumnKind = "bytes"
)

// Column is one column in the canonical schema. udt carries the PostgreSQL
// udt_name (e.g. "uuid", "_text") and is never written to schema.json.
type Column struct {
	Name     string     `json:"name"`
	Kind     ColumnKind `json:"canonical_type"`
	Nullable bool       `json:"nullable"`
	udt      string
}

// Table is one logical table in the canonical schema.
type Table struct {
	Name       string   `json:"name"`
	PrimaryKey []string `json:"primary_key"`
	Columns    []Column `json:"columns"`
	RowCount   int64    `json:"row_count"`
	SHA256     string   `json:"sha256"`
}

// Schema is the table list stored in schema.json, already in import order.
type Schema struct {
	Tables []Table `json:"tables"`
}

// ColumnNames returns column names in canonical order.
func (t Table) ColumnNames() []string {
	out := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		out[i] = c.Name
	}
	return out
}

// Column returns the named column.
func (t Table) Column(name string) (Column, bool) {
	for _, c := range t.Columns {
		if c.Name == name {
			return c, true
		}
	}
	return Column{}, false
}
```

- [ ] **Step 4: 写 `values.go`**

```go
package migrate

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// timeLayout matches repo.sqliteTimeLayout: 24 chars, UTC, 3-digit millis.
const timeLayout = "2006-01-02T15:04:05.000Z"

var timeLayouts = []string{
	"2006-01-02T15:04:05.000Z",
	"2006-01-02T15:04:05.000000Z",
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

func toTime(v any) (time.Time, error) {
	switch x := v.(type) {
	case time.Time:
		return x, nil
	case string:
		s := strings.TrimSpace(x)
		for _, layout := range timeLayouts {
			if t, err := time.Parse(layout, s); err == nil {
				return t, nil
			}
		}
		return time.Time{}, fmt.Errorf("unrecognized timestamp %q", x)
	}
	return time.Time{}, fmt.Errorf("cannot convert %T to time.Time", v)
}

func toBool(v any) (bool, error) {
	switch x := v.(type) {
	case bool:
		return x, nil
	case int:
		return x != 0, nil
	case int64:
		return x != 0, nil
	case float64:
		return x != 0, nil
	case json.Number:
		i, err := x.Int64()
		return i != 0, err
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "1", "true", "t":
			return true, nil
		case "0", "false", "f", "":
			return false, nil
		}
	}
	return false, fmt.Errorf("cannot convert %T to bool", v)
}

func toInt64(v any) (int64, error) {
	switch x := v.(type) {
	case bool:
		if x {
			return 1, nil
		}
		return 0, nil
	case int:
		return int64(x), nil
	case int64:
		return x, nil
	case float64:
		if math.Trunc(x) != x || x < math.MinInt64 || x >= float64(math.MaxInt64) {
			return 0, fmt.Errorf("non-integral or out-of-range value %v", x)
		}
		return int64(x), nil
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i, nil
		}
		f, err := x.Float64()
		if err != nil {
			return 0, err
		}
		if math.Trunc(f) != f || f < math.MinInt64 || f >= float64(math.MaxInt64) {
			return 0, fmt.Errorf("non-integral or out-of-range value %s", x)
		}
		return int64(f), nil
	case string:
		return strconv.ParseInt(strings.TrimSpace(x), 10, 64)
	}
	return 0, fmt.Errorf("cannot convert %T to int64", v)
}

func toFloat64(v any) (float64, error) {
	switch x := v.(type) {
	case float64:
		return x, nil
	case int64:
		return float64(x), nil
	case int:
		return float64(x), nil
	case json.Number:
		return x.Float64()
	case string:
		return strconv.ParseFloat(strings.TrimSpace(x), 64)
	}
	return 0, fmt.Errorf("cannot convert %T to float64", v)
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	case json.Number:
		return x.String()
	case time.Time:
		return x.UTC().Format(timeLayout)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(v)
	}
}

// normalizeValue converts a raw driver value into its canonical JSON value.
// JSON numbers are kept as json.Number so BIGINT precision survives.
func normalizeValue(kind ColumnKind, v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	switch kind {
	case KindTimestamp:
		t, err := toTime(v)
		if err != nil {
			return nil, err
		}
		return t.UTC().Format(timeLayout), nil
	case KindDate:
		t, err := toTime(v)
		if err != nil {
			return nil, err
		}
		return t.UTC().Format("2006-01-02"), nil
	case KindBool:
		return toBool(v)
	case KindInt:
		return toInt64(v)
	case KindFloat:
		return toFloat64(v)
	case KindJSON, KindJSONArray:
		return normalizeJSON(kind, v)
	case KindBytes:
		switch b := v.(type) {
		case []byte:
			return base64.StdEncoding.EncodeToString(b), nil
		case string:
			if strings.HasPrefix(b, `\x`) {
				raw, err := hex.DecodeString(b[2:])
				if err != nil {
					return nil, fmt.Errorf("decode bytea: %w", err)
				}
				return base64.StdEncoding.EncodeToString(raw), nil
			}
			return b, nil
		}
		return nil, fmt.Errorf("cannot normalize %T as bytes", v)
	default:
		return toString(v), nil
	}
}

// normalizeJSON accepts JSON text (string, []byte or json.RawMessage) and
// decoded JSON values. A JSON literal null is indistinguishable from SQL NULL
// in the archive (both become nil); NOT NULL columns reject it on import, so
// no sentinel type is needed. Handling null before the shape check keeps a
// nullable array column from aborting export.
func normalizeJSON(kind ColumnKind, v any) (any, error) {
	switch x := v.(type) {
	case string:
		dec := json.NewDecoder(strings.NewReader(x))
		dec.UseNumber()
		var out any
		if err := dec.Decode(&out); err != nil {
			return nil, fmt.Errorf("invalid JSON: %w", err)
		}
		if out == nil {
			return nil, nil
		}
		return checkJSONShape(kind, out)
	case json.RawMessage:
		return normalizeJSON(kind, string(x))
	case []byte:
		return normalizeJSON(kind, string(x))
	default:
		return checkJSONShape(kind, v)
	}
}

func checkJSONShape(kind ColumnKind, v any) (any, error) {
	if kind == KindJSONArray {
		if _, ok := v.([]any); !ok {
			return nil, fmt.Errorf("expected JSON array, got %T", v)
		}
	}
	return v, nil
}

// encodeValue converts a canonical value into the driver argument for the
// target backend. targetUDT is only consulted for PostgreSQL arrays.
func encodeValue(backend Backend, kind ColumnKind, targetUDT string, v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	switch kind {
	case KindTimestamp:
		t, err := toTime(v)
		if err != nil {
			return nil, err
		}
		if backend == BackendSQLite {
			return t.UTC().Format(timeLayout), nil
		}
		return t.UTC(), nil
	case KindDate:
		if backend == BackendSQLite {
			t, err := toTime(v)
			if err != nil {
				return nil, err
			}
			return t.UTC().Format("2006-01-02"), nil
		}
		return toTime(v)
	case KindBool:
		return toBool(v)
	case KindInt:
		return toInt64(v)
	case KindFloat:
		return toFloat64(v)
	case KindJSON:
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		return json.RawMessage(raw), nil
	case KindJSONArray:
		if backend == BackendPostgres {
			if targetUDT == "_uuid" {
				return toUUIDSlice(v)
			}
			return toStringSlice(v)
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		return json.RawMessage(raw), nil
	case KindInet:
		if backend == BackendPostgres {
			s := toString(v)
			if addr, err := netip.ParseAddr(s); err == nil {
				return addr, nil
			}
			prefix, err := netip.ParsePrefix(s)
			if err != nil {
				return nil, fmt.Errorf("parse inet %q: %w", s, err)
			}
			return prefix, nil
		}
		return toString(v), nil
	case KindBytes:
		return base64.StdEncoding.DecodeString(toString(v))
	default:
		return toString(v), nil
	}
}

func toStringSlice(v any) ([]string, error) {
	list, ok := v.([]any)
	if !ok {
		if s, ok := v.([]string); ok {
			return s, nil
		}
		return nil, fmt.Errorf("expected JSON array, got %T", v)
	}
	out := make([]string, len(list))
	for i, item := range list {
		if item == nil {
			return nil, fmt.Errorf("array element %d is NULL; NULL array elements are not supported", i)
		}
		out[i] = toString(item)
	}
	return out, nil
}

func toUUIDSlice(v any) ([]uuid.UUID, error) {
	list, err := toStringSlice(v)
	if err != nil {
		return nil, err
	}
	out := make([]uuid.UUID, len(list))
	for i, s := range list {
		parsed, err := uuid.Parse(s)
		if err != nil {
			return nil, fmt.Errorf("parse uuid %q: %w", s, err)
		}
		out[i] = parsed
	}
	return out, nil
}
```

- [ ] **Step 5: 运行测试确认通过**

Run: `cd server && go test ./internal/migrate/ -run 'TestNormalize|TestEncode' -v`
Expected: 全部 PASS。

- [ ] **Step 6: 提交（需用户授权）**

```bash
git add server/internal/migrate/kind.go server/internal/migrate/values.go server/internal/migrate/values_test.go
git commit -m "feat(server): add canonical value model for pg-sqlite migration"
```

---

### Task 2: 表策略、JSON/日期登记与拓扑排序

**Files:**
- Create: `server/internal/migrate/tables.go`
- Test: `server/internal/migrate/tables_test.go`

- [ ] **Step 1: 写失败测试**

```go
package migrate

import (
	"reflect"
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
		if pos[edge[0]] > pos[edge[1]] {
			t.Fatalf("%s must precede %s: %#v", edge[0], edge[1], pos)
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
		"babies":               {"birthday": KindDate, "expected_birthday": KindDate},
		"vaccine_records":      {"scheduled_date": KindDate, "actual_date": KindDate},
		"growth_diary_entries": {"entry_date": KindDate},
		"health_documents":     {"document_date": KindDate},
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
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd server && go test ./internal/migrate/ -run 'TestIncluded|TestSort|TestDate' -v`
Expected: FAIL — `undefined: includedTables`.

- [ ] **Step 3: 写 `tables.go`**

```go
package migrate

import (
	"fmt"
	"sort"
	"strings"
)

// tableSet is every logical table in schema_epoch 1.
var tableSet = func() map[string]bool {
	names := []string{
		"admin_sessions", "admin_users", "app_flags", "app_meta", "app_releases",
		"audit_logs", "babies", "baby_album_items", "backup_jobs", "care_record_photos",
		"care_records", "db_backups", "db_connection_configs", "diary_entry_photos",
		"ephemeral_kv", "families", "family_custom_tags", "feedback_replies",
		"feedback_screenshots", "feedback_tickets", "growth_diary_entries",
		"growth_measurements", "health_document_files", "health_documents",
		"invite_tokens", "member_oauth_bindings", "member_sessions", "members",
		"messaging_logs", "milestone_catalog", "ops_requests", "password_reset_links",
		"platform_settings", "registration_invite_redemptions", "registration_invites",
		"schema_migrations", "sequences", "storage_configs", "storage_objects",
		"upload_sessions", "vaccine_catalog", "vaccine_records", "voice_parse_logs",
	}
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = true
	}
	return out
}()

// excludedTables are never copied as row data.
var excludedTables = map[string]bool{
	"schema_migrations": true,
	"ephemeral_kv":      true,
	"sequences":         true,
}

// dropMediaTables are omitted entirely when --drop-media is set.
var dropMediaTables = map[string]bool{
	"storage_objects":        true,
	"baby_album_items":       true,
	"care_record_photos":     true,
	"diary_entry_photos":     true,
	"feedback_screenshots":   true,
	"health_document_files":  true,
	"upload_sessions":        true,
}

// seedTables are replaced wholesale on import instead of merged.
var seedTables = map[string]bool{
	"vaccine_catalog":  true,
	"milestone_catalog": true,
	"platform_settings": true,
	"app_flags":         true,
}

// jsonColumns marks SQLite TEXT columns that hold JSON, because SQLite has no
// JSON column type to introspect.
var jsonColumns = map[string]map[string]ColumnKind{
	"care_records":          {"detail_payload": KindJSON, "tags": KindJSONArray},
	"vaccine_catalog":       {"dose_schedule_months": KindJSON},
	"vaccine_records":       {"detail_payload": KindJSON},
	"platform_settings":     {"value": KindJSON},
	"audit_logs":            {"metadata": KindJSON},
	"baby_album_items":      {"tags": KindJSONArray},
	"growth_diary_entries":  {"album_refs": KindJSONArray},
}

// kindOverrides pins columns whose SQLite declared type cannot express the
// canonical type. DATE columns are TEXT in SQLite.
var kindOverrides = map[string]map[string]ColumnKind{
	"babies":               {"birthday": KindDate, "expected_birthday": KindDate},
	"vaccine_records":      {"scheduled_date": KindDate, "actual_date": KindDate},
	"growth_diary_entries": {"entry_date": KindDate},
	"health_documents":     {"document_date": KindDate},
}

var sequenceNames = []string{
	"family_code_seq", "feedback_ticket_no_seq", "reg_invite_no_seq", "pwd_reset_no_seq",
}

func includedTables(dropMedia bool) map[string]bool {
	out := make(map[string]bool, len(tableSet))
	for name := range tableSet {
		if excludedTables[name] {
			continue
		}
		if dropMedia && dropMediaTables[name] {
			continue
		}
		out[name] = true
	}
	return out
}

func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// tableInfo is a discovered table plus its direct foreign-key parents.
type tableInfo struct {
	Table
	Refs []string
}

// sortTables filters to include and returns a deterministic topological order.
func sortTables(infos []tableInfo, include map[string]bool) ([]Table, error) {
	present := make(map[string]tableInfo, len(infos))
	for _, ti := range infos {
		if !include[ti.Name] {
			continue
		}
		if _, dup := present[ti.Name]; dup {
			return nil, fmt.Errorf("duplicate table in schema discovery: %s", ti.Name)
		}
		present[ti.Name] = ti
	}
	indegree := make(map[string]int, len(present))
	children := make(map[string][]string, len(present))
	for name := range present {
		indegree[name] = 0
	}
	for name, ti := range present {
		seen := map[string]bool{}
		for _, ref := range ti.Refs {
			if ref == name || seen[ref] {
				continue
			}
			seen[ref] = true
			if _, ok := present[ref]; !ok {
				continue
			}
			indegree[name]++
			children[ref] = append(children[ref], name)
		}
	}
	var ready []string
	for name, deg := range indegree {
		if deg == 0 {
			ready = append(ready, name)
		}
	}
	sort.Strings(ready)
	var order []Table
	for len(ready) > 0 {
		name := ready[0]
		ready = ready[1:]
		order = append(order, present[name].Table)
		kids := children[name]
		sort.Strings(kids)
		for _, kid := range kids {
			indegree[kid]--
			if indegree[kid] == 0 {
				ready = append(ready, kid)
			}
		}
		sort.Strings(ready)
	}
	if len(order) != len(present) {
		var stuck []string
		for name, deg := range indegree {
			if deg > 0 {
				stuck = append(stuck, name)
			}
		}
		sort.Strings(stuck)
		return nil, fmt.Errorf("foreign-key cycle; tables that could not be ordered: %s", strings.Join(stuck, ", "))
	}
	return order, nil
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `cd server && go test ./internal/migrate/ -run 'TestIncluded|TestSort|TestDate' -v`
Expected: 全部 PASS。

- [ ] **Step 5: 提交（需用户授权）**

```bash
git add server/internal/migrate/tables.go server/internal/migrate/tables_test.go
git commit -m "feat(server): add migration table policy and dependency ordering"
```

---

### Task 3: 引擎 schema 内省与 canonical 行读取

**Files:**
- Create: `server/internal/migrate/discover.go`
- Create: `server/internal/migrate/scan.go`
- Test: `server/internal/migrate/discover_test.go`

- [ ] **Step 1: 写失败测试**

```go
package migrate

import (
	"context"
	"path/filepath"
	"testing"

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
		{"is_deleted", KindInt},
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
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd server && go test ./internal/migrate/ -run 'TestDiscover|TestScanRows' -v`
Expected: FAIL — `undefined: db` / `undefined: discover`.

- [ ] **Step 3: 写 `discover.go`**

```go
package migrate

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/jackc/pgx/v5"
)

// db wraps a repo backend with the three query methods the migrator needs.
type db struct {
	backend Backend
	dsn     string
	pool    *repo.Postgres
}

func (d *db) Exec(ctx context.Context, sql string, args ...any) (int64, error) {
	tag, err := d.pool.Pool.Exec(ctx, sql, args...)
	return tag.RowsAffected(), err
}

func (d *db) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return d.pool.Pool.Query(ctx, sql, args...)
}

func (d *db) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return d.pool.Pool.QueryRow(ctx, sql, args...)
}

func (d *db) Close() { d.pool.Close() }

// rowQuerier is satisfied by both repo.QueryPool and repo.Tx, so verification
// can read through the import transaction.
type rowQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

var _ rowQuerier = (*db)(nil)
var _ rowQuerier = repo.Tx(nil)

func discover(ctx context.Context, d *db) ([]tableInfo, error) {
	if d.backend == BackendSQLite {
		return discoverSQLite(ctx, d)
	}
	return discoverPostgres(ctx, d)
}

func discoverSQLite(ctx context.Context, d *db) ([]tableInfo, error) {
	rows, err := d.Query(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	infos := make([]tableInfo, 0, len(names))
	for _, name := range names {
		cols, pk, err := sqliteColumns(ctx, d, name)
		if err != nil {
			return nil, fmt.Errorf("table %s: %w", name, err)
		}
		refs, err := sqliteRefs(ctx, d, name)
		if err != nil {
			return nil, fmt.Errorf("table %s fks: %w", name, err)
		}
		infos = append(infos, tableInfo{
			Table: Table{Name: name, PrimaryKey: pk, Columns: cols},
			Refs:  refs,
		})
	}
	return infos, nil
}

func sqliteColumns(ctx context.Context, d *db, table string) ([]Column, []string, error) {
	rows, err := d.Query(ctx, `PRAGMA table_info(`+quoteIdent(table)+`)`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	type pkCol struct {
		pos  int
		name string
	}
	var cols []Column
	var pks []pkCol
	for rows.Next() {
		var cid int
		var name, declType string
		var notNull int
		// The SQLite shim cannot scan into *any; *string handles NULL and text.
		var dflt string
		var pk int
		if err := rows.Scan(&cid, &name, &declType, &notNull, &dflt, &pk); err != nil {
			return nil, nil, err
		}
		cols = append(cols, Column{
			Name:     name,
			Kind:     sqliteKind(table, name, declType),
			Nullable: notNull == 0,
		})
		if pk > 0 {
			pks = append(pks, pkCol{pos: pk, name: name})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	sort.Slice(pks, func(i, j int) bool { return pks[i].pos < pks[j].pos })
	pkNames := make([]string, len(pks))
	for i, p := range pks {
		pkNames[i] = p.name
	}
	return cols, pkNames, nil
}

func sqliteKind(table, column, declType string) ColumnKind {
	if kind, ok := kindOverrides[table][column]; ok {
		return kind
	}
	if kind, ok := jsonColumns[table][column]; ok {
		return kind
	}
	t := strings.ToUpper(declType)
	switch {
	case strings.Contains(t, "TIMESTAMP"), strings.Contains(t, "DATETIME"):
		return KindTimestamp
	case strings.Contains(t, "DATE"):
		return KindDate
	case strings.Contains(t, "BOOL"):
		return KindBool
	case strings.Contains(t, "INT"):
		return KindInt
	case strings.Contains(t, "REAL"), strings.Contains(t, "FLOA"), strings.Contains(t, "DOUB"), strings.Contains(t, "NUMERIC"):
		return KindFloat
	case strings.Contains(t, "BLOB"):
		return KindBytes
	default:
		return KindText
	}
}

func sqliteRefs(ctx context.Context, d *db, table string) ([]string, error) {
	rows, err := d.Query(ctx, `PRAGMA foreign_key_list(`+quoteIdent(table)+`)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	var refs []string
	for rows.Next() {
		var id, seq int
		var refTable, from, to, onUpdate, onDelete, match string
		if err := rows.Scan(&id, &seq, &refTable, &from, &to, &onUpdate, &onDelete, &match); err != nil {
			return nil, err
		}
		if !seen[refTable] {
			seen[refTable] = true
			refs = append(refs, refTable)
		}
	}
	return refs, rows.Err()
}

func discoverPostgres(ctx context.Context, d *db) ([]tableInfo, error) {
	rows, err := d.Query(ctx, `
		SELECT table_name
		FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE'
		ORDER BY table_name`)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	pks, err := postgresPrimaryKeys(ctx, d)
	if err != nil {
		return nil, err
	}
	fks, err := postgresRefs(ctx, d)
	if err != nil {
		return nil, err
	}
	infos := make([]tableInfo, 0, len(names))
	for _, name := range names {
		cols, err := postgresColumns(ctx, d, name)
		if err != nil {
			return nil, fmt.Errorf("table %s: %w", name, err)
		}
		infos = append(infos, tableInfo{
			Table: Table{Name: name, PrimaryKey: pks[name], Columns: cols},
			Refs:  fks[name],
		})
	}
	return infos, nil
}

func postgresColumns(ctx context.Context, d *db, table string) ([]Column, error) {
	rows, err := d.Query(ctx, `
		SELECT column_name, data_type, udt_name, is_nullable
		FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = $1
		ORDER BY ordinal_position`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cols []Column
	for rows.Next() {
		var name, dataType, udt, nullable string
		if err := rows.Scan(&name, &dataType, &udt, &nullable); err != nil {
			return nil, err
		}
		cols = append(cols, Column{
			Name:     name,
			Kind:     postgresKind(dataType, udt),
			Nullable: nullable == "YES",
			udt:      udt,
		})
	}
	return cols, rows.Err()
}

func postgresKind(dataType, udt string) ColumnKind {
	switch udt {
	case "jsonb", "json":
		return KindJSON
	case "uuid":
		return KindUUID
	case "timestamptz", "timestamp":
		return KindTimestamp
	case "date":
		return KindDate
	case "bool":
		return KindBool
	case "int2", "int4", "int8":
		return KindInt
	case "numeric", "float4", "float8":
		return KindFloat
	case "inet":
		return KindInet
	case "bytea":
		return KindBytes
	}
	if strings.HasPrefix(udt, "_") || strings.HasSuffix(udt, "[]") || dataType == "ARRAY" {
		return KindJSONArray
	}
	return KindString
}

func postgresPrimaryKeys(ctx context.Context, d *db) (map[string][]string, error) {
	rows, err := d.Query(ctx, `
		SELECT tc.table_name, kcu.column_name
		FROM information_schema.table_constraints tc
		JOIN information_schema.key_column_usage kcu
		  ON tc.constraint_name = kcu.constraint_name
		 AND tc.table_name = kcu.table_name
		 AND tc.table_schema = kcu.table_schema
		WHERE tc.table_schema = 'public' AND tc.constraint_type = 'PRIMARY KEY'
		ORDER BY tc.table_name, kcu.ordinal_position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var table, col string
		if err := rows.Scan(&table, &col); err != nil {
			return nil, err
		}
		out[table] = append(out[table], col)
	}
	return out, rows.Err()
}

func postgresRefs(ctx context.Context, d *db) (map[string][]string, error) {
	rows, err := d.Query(ctx, `
		SELECT c.relname, r.relname
		FROM pg_constraint con
		JOIN pg_class c ON c.oid = con.conrelid
		JOIN pg_class r ON r.oid = con.confrelid
		JOIN pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_namespace rn ON rn.oid = r.relnamespace
		WHERE con.contype = 'f' AND n.nspname = 'public' AND rn.nspname = 'public'
		ORDER BY c.relname, r.relname`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var table, ref string
		if err := rows.Scan(&table, &ref); err != nil {
			return nil, err
		}
		out[table] = append(out[table], ref)
	}
	return out, rows.Err()
}
```

- [ ] **Step 4: 写 `scan.go`**

```go
package migrate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// scanRows reads every row of table through q and normalizes it with the
// canonical kinds in table. Callers pass either a source pool or the import
// transaction.
func scanRows(ctx context.Context, q rowQuerier, backend Backend, table Table, fn func(map[string]any) error) error {
	if backend == BackendSQLite {
		return scanSQLiteRows(ctx, q, table, fn)
	}
	return scanPostgresRows(ctx, q, table, fn)
}

func orderBy(table Table) string {
	cols := table.PrimaryKey
	if len(cols) == 0 {
		cols = table.ColumnNames()
	}
	quoted := make([]string, len(cols))
	for i, c := range cols {
		quoted[i] = quoteIdent(c)
	}
	return strings.Join(quoted, ", ")
}

func scanSQLiteRows(ctx context.Context, q rowQuerier, table Table, fn func(map[string]any) error) error {
	cols := table.ColumnNames()
	quoted := make([]string, len(cols))
	for i, c := range cols {
		quoted[i] = quoteIdent(c)
	}
	sql := fmt.Sprintf(`SELECT %s FROM %s ORDER BY %s`,
		strings.Join(quoted, ", "), quoteIdent(table.Name), orderBy(table))
	rows, err := q.Query(ctx, sql)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return err
		}
		row := make(map[string]any, len(cols))
		for i, col := range table.Columns {
			v, err := normalizeValue(col.Kind, values[i])
			if err != nil {
				return fmt.Errorf("%s.%s: %w", table.Name, col.Name, err)
			}
			row[col.Name] = v
		}
		if err := fn(row); err != nil {
			return err
		}
	}
	return rows.Err()
}

func scanPostgresRows(ctx context.Context, q rowQuerier, table Table, fn func(map[string]any) error) error {
	sql := fmt.Sprintf(`SELECT to_jsonb(t)::text FROM %s t ORDER BY %s`,
		quoteIdent(table.Name), orderBy(table))
	rows, err := q.Query(ctx, sql)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		dec := json.NewDecoder(strings.NewReader(raw))
		var obj map[string]json.RawMessage
		if err := dec.Decode(&obj); err != nil {
			return fmt.Errorf("decode %s row: %w", table.Name, err)
		}
		row := make(map[string]any, len(table.Columns))
		for _, col := range table.Columns {
			rawJSON, ok := obj[col.Name]
			if !ok {
				return fmt.Errorf("%s: column %s missing from to_jsonb output", table.Name, col.Name)
			}
			// JSON columns are passed through as raw JSON so string scalars
			// keep their identity. Other kinds decode to Go values.
			var raw any
			if col.Kind == KindJSON || col.Kind == KindJSONArray {
				raw = rawJSON
			} else {
				d := json.NewDecoder(bytes.NewReader(rawJSON))
				d.UseNumber()
				if err := d.Decode(&raw); err != nil {
					return fmt.Errorf("%s.%s: %w", table.Name, col.Name, err)
				}
			}
			v, err := normalizeValue(col.Kind, raw)
			if err != nil {
				return fmt.Errorf("%s.%s: %w", table.Name, col.Name, err)
			}
			row[col.Name] = v
		}
		if err := fn(row); err != nil {
			return err
		}
	}
	return rows.Err()
}
```

> `orderBy` is introduced here; Task 8 uses it for sequence-independent checks only. Keep its name unchanged.

- [ ] **Step 5: 运行测试确认通过**

Run: `cd server && go test ./internal/migrate/ -run 'TestDiscover|TestScanRows' -v`
Expected: 全部 PASS。

- [ ] **Step 6: 提交（需用户授权）**

```bash
git add server/internal/migrate/discover.go server/internal/migrate/scan.go server/internal/migrate/discover_test.go
git commit -m "feat(server): discover canonical schema and stream rows"
```

---

### Task 4: 归档写入与读取

**Files:**
- Create: `server/internal/migrate/archive.go`
- Create: `server/internal/migrate/errors.go` (only the sentinel errors; `Options` is added in Task 5)
- Test: `server/internal/migrate/archive_test.go`

- [ ] **Step 1: 写失败测试**

```go
package migrate

import (
	"os"
	"path/filepath"
	"testing"
)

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
	w.schema.Tables = append(w.schema.Tables, t1)
	if err := w.finish(map[string]int64{"family_code_seq": 42}, Manifest{ServerID: "srv_x"}); err != nil {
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
	if len(r.Schema().Tables) != 1 || r.Schema().Tables[0].RowCount != 1 {
		t.Fatalf("schema = %#v", r.Schema())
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
	t1, _ := w.writeTable(Table{Name: "families", PrimaryKey: []string{"id"}, Columns: []Column{{Name: "id", Kind: KindText}}}, func(emit func(map[string]any) error) error {
		return emit(map[string]any{"id": "x"})
	})
	w.schema.Tables = append(w.schema.Tables, t1)
	if err := w.finish(nil, Manifest{}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "extract")
	if err := extractTarGz(path, dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data", "families.jsonl"), []byte(`{"id":"y"}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// openArchive re-extracts the original archive, so tamper detection is
	// asserted on the same tree through the checksum verifier it uses.
	if err := verifyChecksums(dir); err == nil {
		t.Fatal("expected checksum failure")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd server && go test ./internal/migrate/ -run TestArchive -v`
Expected: FAIL — `undefined: createArchive`.

- [ ] **Step 3: 写 `errors.go`**

```go
package migrate

import "errors"

// Exit-code-bearing errors.
var (
	ErrArchiveInvalid = errors.New("archive invalid")
	ErrTargetNotReady = errors.New("target not ready")
	ErrVerifyFailed   = errors.New("verification failed")
	ErrUsage          = errors.New("usage error")
)
```

- [ ] **Step 4: 写 `archive.go`**

```go
package migrate

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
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
	tmp, err := os.CreateTemp("", "dearbaby-table-*.jsonl")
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

func (w *archiveWriter) finish(sequences map[string]int64, manifest Manifest) error {
	manifest.Format = ArchiveFormat
	manifest.FormatVersion = FormatVersion
	manifest.SchemaEpoch = SchemaEpoch
	manifest.Tables = len(w.schema.Tables)
	manifest.Rows = w.totalRows
	if manifest.SnapshotAt == "" {
		manifest.SnapshotAt = time.Now().UTC().Format(timeLayout)
	}
	if sequences == nil {
		sequences = map[string]int64{}
	}
	if err := w.writeJSON("schema.json", w.schema); err != nil {
		return err
	}
	if err := w.writeJSON("sequences.json", sequences); err != nil {
		return err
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
		return err
	}
	if _, err := w.tw.Write(raw); err != nil {
		return err
	}
	if err := w.writeJSON("manifest.json", manifest); err != nil {
		return err
	}
	if err := w.tw.Close(); err != nil {
		return err
	}
	if err := w.gz.Close(); err != nil {
		return err
	}
	if err := w.file.Close(); err != nil {
		return err
	}
	return os.Rename(w.tmpPath, w.path)
}

func (w *archiveWriter) abort() {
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
	if err := verifyChecksums(dir); err != nil {
		return nil, err
	}
	var manifest Manifest
	if err := readJSONFile(filepath.Join(dir, "manifest.json"), &manifest); err != nil {
		return nil, err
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
		return nil, err
	}
	for _, table := range schema.Tables {
		if !tableSet[table.Name] || excludedTables[table.Name] {
			return nil, fmt.Errorf("%w: unexpected table %q", ErrArchiveInvalid, table.Name)
		}
		if len(table.Columns) == 0 {
			return nil, fmt.Errorf("%w: table %q has no columns", ErrArchiveInvalid, table.Name)
		}
		if _, err := os.Stat(filepath.Join(dir, "data", table.Name+".jsonl")); err != nil {
			return nil, fmt.Errorf("%w: missing data file for %s", ErrArchiveInvalid, table.Name)
		}
	}
	files, err := os.ReadDir(filepath.Join(dir, "data"))
	if err != nil {
		return nil, err
	}
	if len(files) != len(schema.Tables) {
		return nil, fmt.Errorf("%w: %d data files for %d tables", ErrArchiveInvalid, len(files), len(schema.Tables))
	}
	sequences := map[string]int64{}
	if err := readJSONFile(filepath.Join(dir, "sequences.json"), &sequences); err != nil {
		return nil, err
	}
	ok = true
	return &Reader{dir: dir, manifest: manifest, schema: schema, sequences: sequences}, nil
}

func (r *Reader) Close() { _ = os.RemoveAll(r.dir) }
func (r *Reader) Manifest() Manifest      { return r.manifest }
func (r *Reader) Schema() Schema          { return r.schema }
func (r *Reader) Sequences() map[string]int64 { return r.sequences }

func (r *Reader) ForEachRow(table string, fn func(map[string]any) error) error {
	f, err := os.Open(filepath.Join(r.dir, "data", table+".jsonl"))
	if err != nil {
		return err
	}
	defer f.Close()
	dec := json.NewDecoder(bufio.NewReader(f))
	dec.UseNumber()
	for {
		var row map[string]any
		if err := dec.Decode(&row); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		if err := fn(row); err != nil {
			return err
		}
	}
}

func extractTarGz(path, dir string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if !validArchiveEntry(hdr.Name) {
			return fmt.Errorf("%w: unexpected entry %q", ErrArchiveInvalid, hdr.Name)
		}
		if hdr.Typeflag != tar.TypeReg {
			return fmt.Errorf("%w: entry %q is not a regular file", ErrArchiveInvalid, hdr.Name)
		}
		target := filepath.Join(dir, filepath.FromSlash(hdr.Name))
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, tr); err != nil {
			out.Close()
			return err
		}
		if err := out.Close(); err != nil {
			return err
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

func verifyChecksums(dir string) error {
	raw, err := os.ReadFile(filepath.Join(dir, "checksums.sha256"))
	if err != nil {
		return err
	}
	listed := map[string]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "  ", 2)
		if len(parts) != 2 {
			return fmt.Errorf("%w: bad checksum line %q", ErrArchiveInvalid, line)
		}
		got, err := fileSHA256(filepath.Join(dir, filepath.FromSlash(parts[1])))
		if err != nil {
			return err
		}
		if got != parts[0] {
			return fmt.Errorf("%w: checksum mismatch for %s", ErrArchiveInvalid, parts[1])
		}
		listed[parts[1]] = true
	}
	entries, err := os.ReadDir(filepath.Join(dir, "data"))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := "data/" + entry.Name()
		if strings.HasSuffix(entry.Name(), ".jsonl") && !listed[name] {
			return fmt.Errorf("%w: %s missing checksum", ErrArchiveInvalid, name)
		}
	}
	return nil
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

func readJSONFile(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}
```

- [ ] **Step 5: 运行测试确认通过**

Run: `cd server && go test ./internal/migrate/ -run TestArchive -v`
Expected: 全部 PASS。

- [ ] **Step 6: 提交（需用户授权）**

```bash
git add server/internal/migrate/archive.go server/internal/migrate/errors.go server/internal/migrate/archive_test.go
git commit -m "feat(server): add migration archive writer and reader"
```

---

### Task 5: 序列、导出器与 `Export`

**Files:**
- Create: `server/internal/migrate/sequences.go`
- Create: `server/internal/migrate/export.go`
- Modify: `server/internal/migrate/errors.go` (append the `Options` struct below the existing sentinel errors)
- Test: `server/internal/migrate/export_test.go`

- [ ] **Step 1: 写失败测试**

```go
package migrate

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestExportSQLiteProducesManifestAndTables(t *testing.T) {
	d, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, d)
	path := filepath.Join(t.TempDir(), "a.tar.gz")
	manifest, err := Export(ctx, Options{
		SourceBackend: BackendSQLite,
		SourceDSN:     d.dsn,
		ArchivePath:   path,
		AppVersion:    "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if manifest.SourceBackend != BackendSQLite || manifest.Tables != 40 {
		t.Fatalf("manifest = %#v", manifest)
	}
	// 7 test rows + 58 rows from sqlite/0002_seed.sql seed tables.
	if manifest.Rows != 65 {
		t.Fatalf("rows = %d, want 65", manifest.Rows)
	}
	if manifest.ServerID != "srv_test" {
		t.Fatalf("server_id = %q", manifest.ServerID)
	}
	r, err := openArchive(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.Sequences()["family_code_seq"] != 42 {
		t.Fatalf("sequences = %#v", r.Sequences())
	}
	var careRows int
	if err := r.ForEachRow("care_records", func(row map[string]any) error {
		careRows++
		if n, ok := row["detail_payload"].(map[string]any)["amount_ml"].(json.Number); !ok || n.String() != "120" {
			t.Fatalf("detail = %#v", row["detail_payload"])
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if careRows != 1 {
		t.Fatalf("care rows = %d", careRows)
	}
}

func TestExportDropMediaScrubsReferences(t *testing.T) {
	d, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, d)
	if _, err := d.Exec(ctx, `INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes) VALUES ($1,$2,'avatars/a.jpg','local','baby_avatar','image/jpeg',10)`,
		"22222222-2222-4222-8222-222222222222", "11111111-1111-4111-8111-111111111111"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `UPDATE babies SET avatar_object_id = $1`, "22222222-2222-4222-8222-222222222222"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{
		SourceBackend: BackendSQLite,
		SourceDSN:     d.dsn,
		ArchivePath:   path,
		DropMedia:     true,
	}); err != nil {
		t.Fatal(err)
	}
	r, err := openArchive(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if len(r.Schema().Tables) != 33 {
		t.Fatalf("tables = %d", len(r.Schema().Tables))
	}
	if err := r.ForEachRow("babies", func(row map[string]any) error {
		if row["avatar_object_id"] != nil {
			t.Fatalf("avatar = %v", row["avatar_object_id"])
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.ForEachRow("growth_diary_entries", func(row map[string]any) error {
		if got := row["album_refs"].([]any); len(got) != 0 {
			t.Fatalf("album_refs = %#v", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// seedMinimalSQLite inserts one row per core table and sets a sequence.
func seedMinimalSQLite(t *testing.T, ctx context.Context, d *db) {
	t.Helper()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO admin_users (id, name, email, role, password_hash) VALUES ($1,'管理员','a@example.com','platform_super','hash')`,
		"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
	exec(`INSERT INTO families (id, family_code, name, super_admin_email) VALUES ($1,'100001','测试之家','a@example.com')`,
		"11111111-1111-4111-8111-111111111111")
	exec(`INSERT INTO members (id, family_id, username, role, password_hash) VALUES ($1,$2,'妈妈','super_admin','hash')`,
		"33333333-3333-4333-8333-333333333333", "11111111-1111-4111-8111-111111111111")
	exec(`INSERT INTO babies (id, family_id, nickname, birthday, privacy_consent_at, privacy_consent_member_id) VALUES ($1,$2,'小橙子','2026-06-01','2026-06-02T03:04:05.678Z',$3)`,
		"44444444-4444-4444-8444-444444444444", "11111111-1111-4111-8111-111111111111", "33333333-3333-4333-8333-333333333333")
	exec(`INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, detail_payload, tags) VALUES ($1,$2,$3,$4,'feeding','formula','2026-06-03T01:02:03.456Z','{"amount_ml":120}','["随手记"]')`,
		"55555555-5555-4555-8555-555555555555", "11111111-1111-4111-8111-111111111111",
		"44444444-4444-4444-8444-444444444444", "33333333-3333-4333-8333-333333333333")
	exec(`INSERT INTO growth_diary_entries (id, family_id, baby_id, creator_id, entry_type, entry_date, title, album_refs) VALUES ($1,$2,$3,$4,'wish','2026-06-04','第一次笑','["11111111-1111-4111-8111-111111111111"]')`,
		"66666666-6666-4666-8666-666666666666", "11111111-1111-4111-8111-111111111111",
		"44444444-4444-4444-8444-444444444444", "33333333-3333-4333-8333-333333333333")
	exec(`INSERT INTO app_meta (key, value) VALUES ('server_id','srv_test')`)
	if _, err := d.Exec(ctx, `UPDATE sequences SET current_value = 42 WHERE name = 'family_code_seq'`); err != nil {
		t.Fatal(err)
	}
}
```

> `db.dsn` 保存被打开的 SQLite 路径或 PG DSN，测试与 CLI 都通过它复用它；不要为迁移器修改 `repo` 包。

- [ ] **Step 2: 运行测试确认失败**

Run: `cd server && go test ./internal/migrate/ -run TestExport -v`
Expected: FAIL — `undefined: Export` / `undefined: Options`.

- [ ] **Step 3: 写 `errors.go`、`sequences.go`、`export.go`**

Append to the existing `errors.go` (the four sentinel errors already exist from Task 4):

```go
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
```

`sequences.go`:

```go
package migrate

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

func readSequences(ctx context.Context, d *db) (map[string]int64, error) {
	out := make(map[string]int64, len(sequenceNames))
	if d.backend == BackendSQLite {
		for _, name := range sequenceNames {
			var v int64
			err := d.QueryRow(ctx, `SELECT current_value FROM sequences WHERE name = $1`, name).Scan(&v)
			if errors.Is(err, pgx.ErrNoRows) {
				v = 0
			} else if err != nil {
				return nil, err
			}
			out[name] = v
		}
		return out, nil
	}
	for _, name := range sequenceNames {
		var last int64
		var called bool
		if err := d.QueryRow(ctx, fmt.Sprintf(`SELECT last_value, is_called FROM %s`, quoteIdent(name))).Scan(&last, &called); err != nil {
			return nil, fmt.Errorf("read sequence %s: %w", name, err)
		}
		if called {
			out[name] = last
		} else if last > 0 {
			out[name] = last - 1
		}
	}
	return out, nil
}
```

`export.go`:

```go
package migrate

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Export writes a canonical archive from the source backend.
func Export(ctx context.Context, opts Options) (*Manifest, error) {
	if opts.ArchivePath == "" {
		return nil, fmt.Errorf("%w: --out is required", ErrUsage)
	}
	src, err := openDB(ctx, opts.SourceBackend, opts.SourceDSN, false)
	if err != nil {
		return nil, err
	}
	defer src.Close()

	infos, err := discover(ctx, src)
	if err != nil {
		return nil, err
	}
	present := make(map[string]bool, len(infos))
	for _, ti := range infos {
		if !tableSet[ti.Name] {
			return nil, fmt.Errorf("source contains unregistered table %q; add it to the table registry before migrating", ti.Name)
		}
		present[ti.Name] = true
	}
	include := includedTables(opts.DropMedia)
	for name := range include {
		if !present[name] {
			return nil, fmt.Errorf("%w: source is missing table %s; schema_epoch %d requires every V1.3 table", ErrArchiveInvalid, name, SchemaEpoch)
		}
	}
	tables, err := sortTables(infos, include)
	if err != nil {
		return nil, err
	}

	w, err := createArchive(opts.ArchivePath)
	if err != nil {
		return nil, err
	}
	for _, table := range tables {
		_, err := w.writeTable(table, func(emit func(map[string]any) error) error {
			return scanRows(ctx, src, src.backend, table, func(row map[string]any) error {
				row = applyExportFixes(table.Name, row)
				if opts.DropMedia {
					var keep bool
					keep, row = applyDropMedia(table.Name, row)
					if !keep {
						return nil
					}
				}
				return emit(row)
			})
		})
		if err != nil {
			w.abort()
			return nil, fmt.Errorf("export table %s: %w", table.Name, err)
		}
	}

	seqs, err := readSequences(ctx, src)
	if err != nil {
		w.abort()
		return nil, err
	}
	serverID, _ := readAppMeta(ctx, src, "server_id")
	sqliteVersion := ""
	if src.backend == BackendSQLite {
		_ = src.QueryRow(ctx, `SELECT sqlite_version()`).Scan(&sqliteVersion)
	}
	sensitive, err := hasSensitiveCiphertext(ctx, src)
	if err != nil {
		w.abort()
		return nil, err
	}
	manifest := Manifest{
		SourceSchemaVersion:         src.pool.CurrentMigrationVersion(ctx),
		AppVersion:                  opts.AppVersion,
		SourceBackend:               opts.SourceBackend,
		SourceSQLiteVersion:         sqliteVersion,
		ServerID:                    serverID,
		SnapshotAt:                  time.Now().UTC().Format(timeLayout),
		IncludesMedia:               !opts.DropMedia,
		IncludesSecretKeys:          false,
		ContainsSensitiveCiphertext: sensitive,
	}
	finalized, err := w.finish(seqs, manifest)
	if err != nil {
		w.abort()
		return nil, err
	}
	return &finalized, nil
}

// applyExportFixes canonicalizes rows whose stored value depends on the engine.
func applyExportFixes(table string, row map[string]any) map[string]any {
	if table == "baby_album_items" && row["taken_month"] == nil {
		row["taken_month"] = deriveTakenMonth(row)
	}
	return row
}

func deriveTakenMonth(row map[string]any) string {
	ts, err := toTime(row["taken_at"])
	if err != nil {
		return ""
	}
	var offset int64
	switch v := row["taken_offset_minutes"].(type) {
	case int64:
		offset = v
	case float64:
		offset = int64(v)
	case json.Number:
		offset, _ = v.Int64()
	}
	return ts.Add(time.Duration(offset) * time.Minute).UTC().Format("2006-01")
}

func applyDropMedia(table string, row map[string]any) (bool, map[string]any) {
	switch table {
	case "babies":
		row["avatar_object_id"] = nil
	case "growth_diary_entries":
		row["album_refs"] = []any{}
	case "app_releases":
		if row["storage_object_id"] != nil {
			return false, nil
		}
	}
	return true, row
}

func readAppMeta(ctx context.Context, d *db, key string) (string, error) {
	var value string
	err := d.QueryRow(ctx, `SELECT value FROM app_meta WHERE key = $1`, key).Scan(&value)
	return value, err
}

func hasSensitiveCiphertext(ctx context.Context, d *db) (bool, error) {
	var n int64
	err := d.QueryRow(ctx, `
		SELECT CASE WHEN EXISTS (SELECT 1 FROM admin_users WHERE twofa_secret_enc IS NOT NULL AND twofa_secret_enc <> '')
		             OR EXISTS (SELECT 1 FROM db_connection_configs WHERE password_enc IS NOT NULL)
		             OR EXISTS (SELECT 1 FROM storage_configs WHERE secret_key_enc IS NOT NULL)
		            THEN 1 ELSE 0 END`).Scan(&n)
	return n != 0, err
}
```

- [ ] **Step 4: 写测试所需的 `openDB`（放在 `discover.go` 末尾）**

```go
// openDB opens a backend. forImport applies the target engine's migrations.
func openDB(ctx context.Context, backend Backend, dsn string, forImport bool) (*db, error) {
	switch backend {
	case BackendSQLite:
		pool, err := repo.OpenSQLite(ctx, repo.SQLiteConfig{Path: dsn})
		if err != nil {
			return nil, err
		}
		return &db{backend: BackendSQLite, dsn: dsn, pool: pool}, nil
	case BackendPostgres:
		if forImport {
			if _, err := setup.RunPostgresMigrations(ctx, dsn); err != nil {
				return nil, err
			}
		}
		pool, err := repo.NewPostgres(ctx, dsn)
		if err != nil {
			return nil, err
		}
		return &db{backend: BackendPostgres, dsn: dsn, pool: pool}, nil
	default:
		return nil, fmt.Errorf("%w: unknown backend %q", ErrUsage, backend)
	}
}
```

Add imports in `discover.go`: `"github.com/HW618/dear-baby/server/internal/setup"`.

- [ ] **Step 5: 运行测试确认通过**

Run: `cd server && go test ./internal/migrate/ -run TestExport -v`
Expected: 全部 PASS。

- [ ] **Step 6: 提交（需用户授权）**

```bash
git add server/internal/repo/postgres.go server/internal/migrate/errors.go server/internal/migrate/sequences.go server/internal/migrate/export.go server/internal/migrate/discover.go server/internal/migrate/export_test.go
git commit -m "feat(server): export sqlite/pg sources into a logical archive"
```

---

### Task 6: 导入器、校验与 SQLite 往返

**Files:**
- Create: `server/internal/migrate/import.go`
- Create: `server/internal/migrate/profiles.go`
- Create: `server/internal/migrate/report.go`
- Test: `server/internal/migrate/import_test.go`

- [ ] **Step 1: 写失败测试**

```go
package migrate

import (
	"path/filepath"
	"testing"
)

func TestSQLiteRoundTrip(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{
		SourceBackend: BackendSQLite,
		SourceDSN:     src.dsn,
		ArchivePath:   archivePath,
	}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	report, err := Import(ctx, Options{
		TargetBackend: BackendSQLite,
		TargetDSN:     targetPath,
		ArchivePath:   archivePath,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified || len(report.Errors) != 0 {
		t.Fatalf("report = %#v", report)
	}

	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var detail, tags string
	if err := dst.QueryRow(ctx, `SELECT detail_payload, tags FROM care_records`).Scan(&detail, &tags); err != nil {
		t.Fatal(err)
	}
	if detail != `{"amount_ml":120}` || tags != `["随手记"]` {
		t.Fatalf("detail=%s tags=%s", detail, tags)
	}
	var seq int64
	if err := dst.QueryRow(ctx, `SELECT current_value FROM sequences WHERE name = 'family_code_seq'`).Scan(&seq); err != nil {
		t.Fatal(err)
	}
	if seq != 42 {
		t.Fatalf("sequence = %d", seq)
	}
}

func TestImportRejectsNonEmptyTarget(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	_, err := Import(ctx, Options{TargetBackend: BackendSQLite, TargetDSN: src.dsn, ArchivePath: archivePath})
	if err == nil {
		t.Fatal("expected non-empty rejection")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd server && go test ./internal/migrate/ -run 'TestSQLiteRoundTrip|TestImportRejects' -v`
Expected: FAIL — `undefined: Import`.

- [ ] **Step 3: 写 `report.go`**

```go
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
	SourceBackend   Backend         `json:"source_backend"`
	TargetBackend   Backend         `json:"target_backend"`
	Archive         string          `json:"archive"`
	FormatVersion   int             `json:"format_version"`
	SchemaEpoch     int             `json:"schema_epoch"`
	Tables          []TableReport   `json:"tables"`
	Sequences       map[string]int64 `json:"sequences"`
	DroppedTables   []string        `json:"dropped_tables,omitempty"`
	SecretsStripped bool            `json:"secrets_stripped"`
	Identity        string          `json:"identity"`
	Verified        bool            `json:"verified"`
	DurationMS      int64           `json:"duration_ms"`
	Errors          []string        `json:"errors,omitempty"`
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
```

- [ ] **Step 4: 写 `profiles.go`**

```go
package migrate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/jackc/pgx/v5"
)

func applyProfiles(ctx context.Context, tx repo.Tx, opts Options) error {
	if opts.ResetAdmin2FA || opts.Secrets == "strip" {
		if _, err := tx.Exec(ctx, `UPDATE admin_users SET twofa_enabled = $1, twofa_secret_enc = NULL, force_twofa_setup = $2`, false, false); err != nil {
			return fmt.Errorf("reset admin 2fa: %w", err)
		}
	}
	if opts.Secrets != "strip" {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE db_connection_configs SET password_enc = NULL`); err != nil {
		return fmt.Errorf("strip db password: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE storage_configs SET secret_key_enc = NULL, access_key = NULL`); err != nil {
		return fmt.Errorf("strip storage secret: %w", err)
	}
	for _, key := range []string{"messaging.smtp_config", "messaging.sms_config"} {
		if err := stripMessagingSetting(ctx, tx, key); err != nil {
			return err
		}
	}
	return nil
}

func stripMessagingSetting(ctx context.Context, tx repo.Tx, key string) error {
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT value FROM platform_settings WHERE key = $1`, key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", key, err)
	}
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		return fmt.Errorf("parse %s: %w", key, err)
	}
	delete(value, "password_enc")
	delete(value, "access_key_id")
	delete(value, "access_key_secret_enc")
	value["configured"] = false
	if key == "messaging.smtp_config" {
		value["secret_ref"] = "env:SMTP_PASSWORD"
	} else {
		value["secret_ref"] = "env:SMS_ACCESS_KEY"
	}
	out, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE platform_settings SET value = $1 WHERE key = $2`, json.RawMessage(out), key); err != nil {
		return fmt.Errorf("strip %s: %w", key, err)
	}
	return nil
}
```

- [ ] **Step 5: 写 `import.go`**

```go
package migrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/repo"
)

// Import loads an archive into an empty target.
func Import(ctx context.Context, opts Options) (*Report, error) {
	started := time.Now()
	opts.Identity = normalizeProfile(opts.Identity, "keep")
	opts.Secrets = normalizeProfile(opts.Secrets, "keep")
	if opts.Identity != "keep" && opts.Identity != "adopt" {
		return nil, fmt.Errorf("%w: invalid --identity %q", ErrUsage, opts.Identity)
	}
	if opts.Secrets != "keep" && opts.Secrets != "strip" {
		return nil, fmt.Errorf("%w: invalid --secrets %q", ErrUsage, opts.Secrets)
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = 500
	}
	report := &Report{
		TargetBackend:   opts.TargetBackend,
		Archive:         opts.ArchivePath,
		Identity:        opts.Identity,
		SecretsStripped: opts.Secrets == "strip",
		Sequences:       map[string]int64{},
	}
	ar, err := openArchive(opts.ArchivePath)
	if err != nil {
		return nil, err
	}
	defer ar.Close()
	manifest := ar.Manifest()
	report.SourceBackend = manifest.SourceBackend
	report.FormatVersion = manifest.FormatVersion
	report.SchemaEpoch = manifest.SchemaEpoch

	target, err := openDB(ctx, opts.TargetBackend, opts.TargetDSN, true)
	if err != nil {
		return nil, err
	}
	defer target.Close()
	if err := ensureEmpty(ctx, target); err != nil {
		return nil, err
	}

	infos, err := discover(ctx, target)
	if err != nil {
		return nil, err
	}
	targetByName := make(map[string]tableInfo, len(infos))
	for _, ti := range infos {
		targetByName[ti.Name] = ti
	}
	archiveByName := make(map[string]Table, len(ar.Schema().Tables))
	archiveSet := make(map[string]bool, len(ar.Schema().Tables))
	for _, t := range ar.Schema().Tables {
		archiveByName[t.Name] = t
		archiveSet[t.Name] = true
		targetTable, ok := targetByName[t.Name]
		if !ok {
			return nil, fmt.Errorf("%w: target is missing table %s", ErrTargetNotReady, t.Name)
		}
		if err := checkColumnSets(t, targetTable.Table); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrTargetNotReady, err)
		}
	}
	order, err := sortTables(infos, archiveSet)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTargetNotReady, err)
	}

	if target.backend == BackendSQLite {
		if _, err := target.Exec(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
			return nil, err
		}
		defer func() {
			_, _ = target.Exec(context.Background(), `PRAGMA foreign_keys = ON`)
		}()
	}

	tx, err := target.pool.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()

	skipped := map[string]bool{}
	for _, tt := range order {
		at := archiveByName[tt.Name]
		if seedTables[tt.Name] && at.RowCount == 0 {
			skipped[tt.Name] = true
			report.Tables = append(report.Tables, TableReport{Name: tt.Name, Archived: 0, Skipped: true})
			continue
		}
		if tt.Name == "app_meta" && opts.Identity == "keep" {
			skipped[tt.Name] = true
			report.Tables = append(report.Tables, TableReport{Name: tt.Name, Archived: at.RowCount, Skipped: true})
			continue
		}
		imported, err := insertTable(ctx, tx, target.backend, at, targetByName[tt.Name].Table, ar, opts.BatchSize)
		if err != nil {
			return nil, fmt.Errorf("import table %s: %w", tt.Name, err)
		}
		report.Tables = append(report.Tables, TableReport{Name: tt.Name, Archived: at.RowCount, Imported: imported})
	}
	for _, name := range sequenceNames {
		if value, ok := ar.Sequences()[name]; ok {
			report.Sequences[name] = value
		}
	}
	for _, name := range sequenceNames {
		if err := writeSequence(ctx, tx, target.backend, name, report.Sequences[name]); err != nil {
			return nil, err
		}
	}
	// Verify against the archive before scrubbing secrets: --secrets strip
	// intentionally changes these rows, so it must run after the checksum
	// comparison and still inside the same transaction.
	if err := verify(ctx, tx, target.backend, ar.Schema(), skipped, report); err != nil {
		return nil, err
	}
	if err := applyProfiles(ctx, tx, opts); err != nil {
		return nil, err
	}
	report.SecretsStripped = opts.Secrets == "strip"

	if target.backend == BackendSQLite {
		if err := sqlitePostChecks(ctx, tx); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	committed = true
	report.Verified = true

	if target.backend == BackendSQLite {
		if _, err := target.Exec(ctx, `PRAGMA foreign_keys = ON`); err != nil {
			return nil, err
		}
	}
	report.DroppedTables = droppedTableNames(ar.Schema())
	report.DurationMS = time.Since(started).Milliseconds()
	if err := writeReport(opts.ReportPath, report); err != nil {
		return nil, err
	}
	return report, nil
}

func normalizeProfile(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func ensureEmpty(ctx context.Context, d *db) error {
	var families, admins int64
	if err := d.QueryRow(ctx, `SELECT count(*) FROM families`).Scan(&families); err != nil {
		return err
	}
	if err := d.QueryRow(ctx, `SELECT count(*) FROM admin_users`).Scan(&admins); err != nil {
		return err
	}
	if families != 0 || admins != 0 {
		return fmt.Errorf("%w: target has families=%d admin_users=%d; v1 import requires an empty target", ErrTargetNotReady, families, admins)
	}
	return nil
}

func checkColumnSets(archive, target Table) error {
	seen := make(map[string]bool, len(target.Columns))
	for _, c := range target.Columns {
		seen[c.Name] = true
	}
	if len(seen) != len(archive.Columns) {
		return fmt.Errorf("table %s column count differs: archive=%d target=%d", archive.Name, len(archive.Columns), len(seen))
	}
	for _, c := range archive.Columns {
		if !seen[c.Name] {
			return fmt.Errorf("table %s: target is missing column %s", archive.Name, c.Name)
		}
	}
	return nil
}

func insertTable(ctx context.Context, tx repo.Tx, backend Backend, archiveTable, targetTable Table, ar *Reader, batchSize int) (int64, error) {
	targetCols := make(map[string]Column, len(targetTable.Columns))
	for _, c := range targetTable.Columns {
		targetCols[c.Name] = c
	}
	// Seed tables already contain target-generated rows. Delete them first:
	// an UPDATE would fire the updated_at trigger and break checksum
	// verification, while a plain INSERT preserves the archived timestamps.
	if seedTables[archiveTable.Name] && archiveTable.RowCount > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM `+quoteIdent(archiveTable.Name)); err != nil {
			return 0, err
		}
	}
	var imported int64
	var args []any
	batchRows := 0
	flush := func() error {
		if batchRows == 0 {
			return nil
		}
		sql := insertBatchSQL(archiveTable, batchRows)
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			return err
		}
		imported += int64(batchRows)
		args = args[:0]
		batchRows = 0
		return nil
	}
	err := ar.ForEachRow(archiveTable.Name, func(row map[string]any) error {
		for _, col := range archiveTable.Columns {
			tc, ok := targetCols[col.Name]
			if !ok {
				return fmt.Errorf("target column %s.%s missing", targetTable.Name, col.Name)
			}
			arg, err := encodeValue(backend, tc.Kind, tc.udt, row[col.Name])
			if err != nil {
				return fmt.Errorf("%s.%s: %w", archiveTable.Name, col.Name, err)
			}
			args = append(args, arg)
		}
		batchRows++
		if batchRows >= batchSize {
			return flush()
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if err := flush(); err != nil {
		return 0, err
	}
	return imported, nil
}

func insertBatchSQL(table Table, rows int) string {
	var b strings.Builder
	b.WriteString("INSERT INTO ")
	b.WriteString(quoteIdent(table.Name))
	b.WriteString(" (")
	cols := table.ColumnNames()
	for i, c := range cols {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(quoteIdent(c))
	}
	b.WriteString(") VALUES ")
	n := 1
	for r := 0; r < rows; r++ {
		if r > 0 {
			b.WriteString(", ")
		}
		b.WriteString("(")
		for c := range cols {
			if c > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "$%d", n)
			n++
		}
		b.WriteString(")")
	}
	return b.String()
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func verify(ctx context.Context, tx repo.Tx, backend Backend, schema Schema, skipped map[string]bool, report *Report) error {
	index := map[string]int{}
	for i, tr := range report.Tables {
		index[tr.Name] = i
	}
	for _, table := range schema.Tables {
		if skipped[table.Name] {
			continue
		}
		var count int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+quoteIdent(table.Name)).Scan(&count); err != nil {
			return err
		}
		if count != table.RowCount {
			return fmt.Errorf("%w: %s has %d rows, archive has %d", ErrVerifyFailed, table.Name, count, table.RowCount)
		}
		h := sha256.New()
		enc := json.NewEncoder(h)
		if err := scanRows(ctx, tx, backend, table, func(row map[string]any) error {
			return enc.Encode(row)
		}); err != nil {
			return err
		}
		got := hex.EncodeToString(h.Sum(nil))
		if got != table.SHA256 {
			return fmt.Errorf("%w: %s checksum %s, archive %s", ErrVerifyFailed, table.Name, got, table.SHA256)
		}
		if i, ok := index[table.Name]; ok {
			report.Tables[i].Verified = true
		}
	}
	return nil
}

func droppedTableNames(schema Schema) []string {
	included := map[string]bool{}
	for _, t := range schema.Tables {
		included[t.Name] = true
	}
	var out []string
	for name := range dropMediaTables {
		if !included[name] {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func sqlitePostChecks(ctx context.Context, d repo.Tx) error {
	var status string
	if err := d.QueryRow(ctx, `PRAGMA integrity_check`).Scan(&status); err != nil {
		return err
	}
	if status != "ok" {
		return fmt.Errorf("%w: sqlite integrity_check = %q", ErrVerifyFailed, status)
	}
	rows, err := d.Query(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		return fmt.Errorf("%w: sqlite foreign_key_check reported a violation", ErrVerifyFailed)
	}
	return rows.Err()
}
```

- [ ] **Step 6: 写 `writeSequence`（追加到 `sequences.go`）**

```go
func writeSequence(ctx context.Context, tx repo.Tx, backend Backend, name string, value int64) error {
	if !containsString(sequenceNames, name) {
		return fmt.Errorf("%w: unknown sequence %q", ErrArchiveInvalid, name)
	}
	if value < 0 {
		return fmt.Errorf("%w: negative sequence %s", ErrArchiveInvalid, name)
	}
	if backend == BackendSQLite {
		_, err := tx.Exec(ctx, `
			INSERT INTO sequences (name, current_value) VALUES ($1, $2)
			ON CONFLICT (name) DO UPDATE SET current_value = max(sequences.current_value, excluded.current_value)`,
			name, value)
		return err
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_class WHERE relkind = 'S' AND relname = $1)`, name).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%w: postgres sequence %s missing", ErrTargetNotReady, name)
	}
	if value == 0 {
		_, err := tx.Exec(ctx, `SELECT setval($1::regclass, 1, false)`, name)
		return err
	}
	_, err := tx.Exec(ctx, `SELECT setval($1::regclass, $2, true)`, name, value)
	return err
}
```

> PostgreSQL 的 `setval` 不参与事务回滚：导入失败时序列可能已前进，但目标仍为空，重试时 `max(目标值, 归档值)` 不会重复发号；在报告中说明即可。

- [ ] **Step 7: 运行测试确认通过**

Run: `cd server && go test ./internal/migrate/ -run 'TestSQLiteRoundTrip|TestImportRejects' -v`
Expected: 全部 PASS。

- [ ] **Step 8: 提交（需用户授权）**

```bash
git add server/internal/migrate/import.go server/internal/migrate/profiles.go server/internal/migrate/report.go server/internal/migrate/sequences.go server/internal/migrate/import_test.go
git commit -m "feat(server): import archives into sqlite with verification"
```

**Task 6 review amendments（实现后按三轮质量审查落地，代码以此为准）**

- 媒体墓碑：导出跳过父记录为墓碑的 `care_record_photos`（目标插入校验不允许）；导入把 `storage_objects` 所有非 `active` 行临时写成 `active`（`deleted` 行同时清空 `deleted_at`），加载后恢复 `status`/`deleted_at`，再做校验（设计 §5.3）。
- `insertTable` 增加 `transform func(map[string]any) error` 参数；`storage_objects` 用它在加载时记录需要恢复的对象。
- `NOT NULL` 的 `json` 列遇到归档 `null` 时写入 JSON 字面量 `null`（PG `json.RawMessage("null")`、SQLite `"null"`），不写 SQL NULL。
- 提交后收尾失败返回 `(report, "import committed but ...")`；`Report.Errors` 删除。
- `--identity keep` 整表跳过 `app_meta`（实例身份，当前仅 `server_id`）；`adopt` 整表导入。
- PostgreSQL 序列导入同样取 `max(目标当前值, 归档值)`，限定 `public` schema，目标领先时不动；SQLite 批量设 1000 行上限并回读 `PRAGMA foreign_keys` 断言已关闭。
- `--drop-media` 导入提交前检查无媒体悬挂引用；归档打开时核对每表 JSONL 行数与 `row_count`。
- 测试新增：墓碑对象为 `orphan`/`deleted` 的相册与日记、删除护理记录的照片过滤、`BatchSize=1`、序列目标领先、JSON `null`、`--secrets strip` 空配置、提交后报告失败、201 个对象分批恢复、列不一致、行数不一致。
- 所有提交步骤仍需用户明确授权；本轮未提交。

---

### Task 7: `--drop-media` 导入测试与 `app_meta` 身份策略

**Files:**
- Modify: `server/internal/migrate/import_test.go` (append tests)
- Test: `server/internal/migrate/import_test.go`

- [ ] **Step 1: 追加失败测试**

```go
func TestDropMediaRoundTrip(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	if _, err := src.Exec(ctx, `INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes) VALUES ($1,$2,'avatars/a.jpg','local','baby_avatar','image/jpeg',10)`,
		"22222222-2222-4222-8222-222222222222", "11111111-1111-4111-8111-111111111111"); err != nil {
		t.Fatal(err)
	}
	if _, err := src.Exec(ctx, `UPDATE babies SET avatar_object_id = $1`, "22222222-2222-4222-8222-222222222222"); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath, DropMedia: true}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	if _, err := Import(ctx, Options{TargetBackend: BackendSQLite, TargetDSN: targetPath, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	for _, table := range []string{"storage_objects", "baby_album_items", "care_record_photos"} {
		var n int64
		if err := dst.QueryRow(ctx, `SELECT count(*) FROM `+quoteIdent(table)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("%s has %d rows", table, n)
		}
	}
	var avatar any
	if err := dst.QueryRow(ctx, `SELECT avatar_object_id FROM babies`).Scan(&avatar); err != nil {
		t.Fatal(err)
	}
	if avatar != nil {
		t.Fatalf("avatar = %v", avatar)
	}
	var refs string
	if err := dst.QueryRow(ctx, `SELECT album_refs FROM growth_diary_entries`).Scan(&refs); err != nil {
		t.Fatal(err)
	}
	if refs != "[]" {
		t.Fatalf("album_refs = %s", refs)
	}
}

func TestIdentityKeepSkipsAppMeta(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	report, err := Import(ctx, Options{TargetBackend: BackendSQLite, TargetDSN: targetPath, ArchivePath: archivePath, Identity: "keep"})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified {
		t.Fatal("verification failed")
	}
	skipped := false
	for _, tr := range report.Tables {
		if tr.Name == "app_meta" && tr.Skipped {
			skipped = true
		}
	}
	if !skipped {
		t.Fatal("app_meta must be reported as skipped")
	}
	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var n int64
	if err := dst.QueryRow(ctx, `SELECT count(*) FROM app_meta WHERE key = 'server_id'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("app_meta.server_id rows = %d", n)
	}
}

func TestIdentityAdoptImportsAppMeta(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	if _, err := Import(ctx, Options{TargetBackend: BackendSQLite, TargetDSN: targetPath, ArchivePath: archivePath, Identity: "adopt"}); err != nil {
		t.Fatal(err)
	}
	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var value string
	if err := dst.QueryRow(ctx, `SELECT value FROM app_meta WHERE key = 'server_id'`).Scan(&value); err != nil {
		t.Fatal(err)
	}
	if value != "srv_test" {
		t.Fatalf("server_id = %q", value)
	}
}
```

`report.DroppedTables` for a normal export: `droppedTableNames` returns tables in `dropMediaTables` not included. For a full export, all are included → empty. Good.

- [ ] **Step 2: 运行测试确认通过/失败**

Run: `cd server && go test ./internal/migrate/ -run 'TestDropMedia|TestIdentity' -v`
Expected: PASS after the implementation from Task 6. If `TestIdentityKeepSkipsAppMeta` fails on `report.Verified`, apply the test correction above.

- [ ] **Step 3: 提交（需用户授权）**

```bash
git add server/internal/migrate/import_test.go
git commit -m "test(server): cover drop-media and identity profiles"
```

---

### Task 8: PostgreSQL 导出/导入

**Files:**
- Modify: `server/internal/migrate/import_test.go` (append PG test)
- Test: `server/internal/migrate/postgres_test.go`

- [ ] **Step 1: 写 PG 往返测试（无 DSN 时跳过）**

```go
package migrate

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/HW618/dear-baby/server/internal/setup"
)

func postgresTestDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("MIGRATION_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("MIGRATION_TEST_PG_DSN not set")
	}
	ctx := context.Background()
	pool, err := repo.NewPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Pool.Exec(ctx, `DROP SCHEMA public CASCADE`); err != nil {
		pool.Close()
		t.Fatalf("drop schema: %v", err)
	}
	if _, err := pool.Pool.Exec(ctx, `CREATE SCHEMA public`); err != nil {
		pool.Close()
		t.Fatalf("create schema: %v", err)
	}
	pool.Close()
	if _, err := setup.RunPostgresMigrations(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	return dsn
}

func TestPostgresToSQLiteRoundTrip(t *testing.T) {
	dsn := postgresTestDSN(t)
	ctx := context.Background()
	pg, err := repo.NewPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	seedMinimalPostgres(t, ctx, pg)
	pg.Close()

	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendPostgres, SourceDSN: dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	report, err := Import(ctx, Options{TargetBackend: BackendSQLite, TargetDSN: targetPath, ArchivePath: archivePath})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified {
		t.Fatal("not verified")
	}
	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var detail string
	if err := dst.QueryRow(ctx, `SELECT detail_payload FROM care_records`).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	if detail != `{"amount_ml":120}` {
		t.Fatalf("detail = %s", detail)
	}
}

func seedMinimalPostgres(t *testing.T, ctx context.Context, pg *repo.Postgres) {
	t.Helper()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pg.Pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO admin_users (id, name, email, role, password_hash) VALUES ($1,'管理员','a@example.com','platform_super','hash')`, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
	exec(`INSERT INTO families (id, family_code, name, super_admin_email) VALUES ($1,'100001','测试之家','a@example.com')`, "11111111-1111-4111-8111-111111111111")
	exec(`INSERT INTO members (id, family_id, username, role, password_hash) VALUES ($1,$2,'妈妈','super_admin','hash')`, "33333333-3333-4333-8333-333333333333", "11111111-1111-4111-8111-111111111111")
	exec(`INSERT INTO babies (id, family_id, nickname, birthday, privacy_consent_at, privacy_consent_member_id) VALUES ($1,$2,'小橙子','2026-06-01','2026-06-02T03:04:05.678Z',$3)`, "44444444-4444-4444-8444-444444444444", "11111111-1111-4111-8111-111111111111", "33333333-3333-4333-8333-333333333333")
	exec(`INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, detail_payload, tags) VALUES ($1,$2,$3,$4,'feeding','formula','2026-06-03T01:02:03.456Z','{"amount_ml":120}', ARRAY['随手记'])`, "55555555-5555-4555-8555-555555555555", "11111111-1111-4111-8111-111111111111", "44444444-4444-4444-8444-444444444444", "33333333-3333-4333-8333-333333333333")
	exec(`INSERT INTO app_meta (key, value) VALUES ('server_id','srv_pg') ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`)
}
```

- [ ] **Step 2: 运行（无 DSN 应跳过）**

Run: `cd server && go test ./internal/migrate/ -run TestPostgresToSQLite -v`
Expected: `--- SKIP: ... MIGRATION_TEST_PG_DSN not set`.

- [ ] **Step 3: 用 Docker 启动临时 PG 并运行**

```bash
docker run -d --name dearbaby-migrate-pg -p 55433:5432 \
  -e POSTGRES_PASSWORD=test -e POSTGRES_DB=dearbaby_test postgres:16.2
sleep 5
MIGRATION_TEST_PG_DSN='postgres://postgres:test@127.0.0.1:55433/dearbaby_test?sslmode=disable' \
  go test ./internal/migrate/ -run TestPostgresToSQLite -v
docker rm -f dearbaby-migrate-pg
```
Expected: PASS.

- [ ] **Step 4: 提交（需用户授权）**

```bash
git add server/internal/migrate/postgres_test.go
git commit -m "test(server): add postgres to sqlite round-trip test"
```

**Task 8 amendments（实现后以代码为准）**

- PG 序列读取修正：`pg_sequence` 没有 `last_value`/`is_called`；`writeSequence` 先按 `pg_class` + `public` 命名空间确认序列存在，再直接 `SELECT last_value, is_called FROM public.<seq>`，按 `is_called=false → last-1` 换算，仅目标落后时 `setval`。
- SQLite 布尔列修正：新增 `boolColumns` 注册表（26 列/17 表，覆盖 `000001`–`000006` 的 `BOOLEAN` 列及 `ADD COLUMN`），`sqliteKind` 优先返回 `KindBool`，否则 SQLite 重导出为 `0/1`、与 PG 的 `false/true` 校验和不一致。`tables_test.go` 校验注册表与真实 SQLite schema 一致。
- 新增 `postgres_test.go` 四个 PG 集成测试：PG→SQLite、SQLite→PG、PG→归档A→SQLite→归档B→PG 的逐表 SHA-256 一致、PG 源 `--drop-media` 无悬挂引用。
- 提交步骤仍需用户明确授权；本轮未提交。

---

### Task 9: CLI 子命令与 `main.go` 注册

**Files:**
- Create: `server/internal/migrate/cli.go`
- Modify: `server/cmd/server/main.go`
- Test: `server/internal/migrate/cli_test.go`

- [ ] **Step 1: 写失败测试**

```go
package migrate

import (
	"bytes"
	"path/filepath"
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
	code := RunMigrateCLI([]string{"--secrets", "bogus"}, &out, &errOut)
	if code != 2 {
		t.Fatalf("code = %d, stderr = %s", code, errOut.String())
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd server && go test ./internal/migrate/ -run 'TestArchiveCLI|TestMigrateCLI' -v`
Expected: FAIL — `undefined: RunArchiveCLI`.

- [ ] **Step 3: 写 `cli.go`**

```go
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

// RunMigrateCLI handles: migrate --from --to.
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
			fmt.Fprintln(stderr, err)
			return 1
		}
		archivePath = tmp.Name()
		tmp.Close()
		_ = os.Remove(archivePath)
		defer os.Remove(archivePath)
	}
	appVersion := config.LoadFromEnv().ServerVersion
	manifest, err := Export(ctx, Options{
		SourceBackend: Backend(*from), SourceDSN: *fromDSN,
		ArchivePath: archivePath, DropMedia: *dropMedia, AppVersion: appVersion,
	})
	if err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "exported %d tables / %d rows to %s\n", manifest.Tables, manifest.Rows, archivePath)
	rep, err := Import(ctx, Options{
		TargetBackend: Backend(*to), TargetDSN: *toDSN,
		ArchivePath: archivePath, ReportPath: *report,
		Identity: *identity, Secrets: *secrets, ResetAdmin2FA: *reset2FA,
	})
	if err != nil {
		return fail(stderr, err)
	}
	printReport(stdout, rep)
	return 0
}

func runExportCLI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("archive export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	from := fs.String("from", "sqlite", "source backend: sqlite|postgres")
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
	if err != nil {
		return fail(stderr, err)
	}
	raw, _ := json.MarshalIndent(manifest, "", "  ")
	fmt.Fprintln(stdout, string(raw))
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
	if err != nil {
		return fail(stderr, err)
	}
	printReport(stdout, rep)
	return 0
}

func printReport(w io.Writer, rep *Report) {
	raw, _ := json.MarshalIndent(rep, "", "  ")
	fmt.Fprintln(w, string(raw))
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
		return 1
	}
}
```

- [ ] **Step 4: 在 `server/cmd/server/main.go` 注册子命令**

`main.go` 当前只有一条 `if os.Args[1] == "restore"`。把它替换为：

```go
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "restore":
			os.Exit(runRestoreCLI(os.Args[2:]))
		case "archive":
			os.Exit(migrate.RunArchiveCLI(os.Args[2:], os.Stdout, os.Stderr))
		case "migrate":
			os.Exit(migrate.RunMigrateCLI(os.Args[2:], os.Stdout, os.Stderr))
		}
	}
```

并在 import 块加入：

```go
	"github.com/HW618/dear-baby/server/internal/migrate"
```

- [ ] **Step 5: 运行测试确认通过**

Run: `cd server && go test ./internal/migrate/ -run 'TestArchiveCLI|TestMigrateCLI' -v`
Expected: 全部 PASS。

- [ ] **Step 6: 构建 CLI 并查看帮助**

Run: `cd server && go build -o /tmp/dearbaby-server ./cmd/server && /tmp/dearbaby-server migrate --help`
Expected: 打印 `-from`、`-to`、`-drop-media` 等参数，退出码 2（`flag.ErrHelp` 的约定）。

- [ ] **Step 7: 提交（需用户授权）**

```bash
git add server/internal/migrate/cli.go server/internal/migrate/cli_test.go server/cmd/server/main.go
git commit -m "feat(server): add archive and migrate CLI subcommands"
```

---

### Task 10: 用户场景测试（云 PG → NAS SQLite，只迁记录）

**Files:**
- Modify: `server/internal/migrate/postgres_test.go`
- Test: `server/internal/migrate/postgres_test.go`

- [ ] **Step 1: 追加失败测试**

```go
func TestPostgresToSQLiteDropMediaRehearsal(t *testing.T) {
	dsn := postgresTestDSN(t)
	ctx := context.Background()
	pg, err := repo.NewPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	seedMinimalPostgres(t, ctx, pg)
	if _, err := pg.Pool.Exec(ctx, `
		INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes)
		VALUES ('22222222-2222-4222-8222-222222222222','11111111-1111-4111-8111-111111111111','avatars/a.jpg','local','baby_avatar','image/jpeg',10)`); err != nil {
		pg.Close()
		t.Fatal(err)
	}
	if _, err := pg.Pool.Exec(ctx, `UPDATE babies SET avatar_object_id = '22222222-2222-4222-8222-222222222222'`); err != nil {
		pg.Close()
		t.Fatal(err)
	}
	if _, err := pg.Pool.Exec(ctx, `UPDATE admin_users SET twofa_enabled = TRUE, twofa_secret_enc = 'ciphertext', force_twofa_setup = TRUE`); err != nil {
		pg.Close()
		t.Fatal(err)
	}
	pg.Close()

	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{
		SourceBackend: BackendPostgres, SourceDSN: dsn, ArchivePath: archivePath, DropMedia: true,
	}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "nas.db")
	report, err := Import(ctx, Options{
		TargetBackend: BackendSQLite, TargetDSN: targetPath, ArchivePath: archivePath,
		Identity: "keep", Secrets: "strip",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified || !report.SecretsStripped {
		t.Fatalf("report = %#v", report)
	}
	foundStorage := false
	for _, name := range report.DroppedTables {
		if name == "storage_objects" {
			foundStorage = true
		}
	}
	if !foundStorage {
		t.Fatalf("dropped tables = %#v", report.DroppedTables)
	}

	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var twoFA int
	var twoFASecret any
	if err := dst.QueryRow(ctx, `SELECT twofa_enabled, twofa_secret_enc FROM admin_users`).Scan(&twoFA, &twoFASecret); err != nil {
		t.Fatal(err)
	}
	if twoFA != 0 || twoFASecret != nil {
		t.Fatalf("2fa = %d / %v", twoFA, twoFASecret)
	}
	var avatar any
	if err := dst.QueryRow(ctx, `SELECT avatar_object_id FROM babies`).Scan(&avatar); err != nil {
		t.Fatal(err)
	}
	if avatar != nil {
		t.Fatalf("avatar = %v", avatar)
	}
	var storageRows int64
	if err := dst.QueryRow(ctx, `SELECT count(*) FROM storage_objects`).Scan(&storageRows); err != nil {
		t.Fatal(err)
	}
	if storageRows != 0 {
		t.Fatalf("storage_objects rows = %d", storageRows)
	}
}
```

- [ ] **Step 2: 无 DSN 时确认跳过**

Run: `cd server && go test ./internal/migrate/ -run TestPostgresToSQLiteDropMediaRehearsal -v`
Expected: `--- SKIP: ... MIGRATION_TEST_PG_DSN not set`.

- [ ] **Step 3: 用 Docker 运行**

```bash
docker run -d --name dearbaby-migrate-pg -p 55433:5432 \
  -e POSTGRES_PASSWORD=test -e POSTGRES_DB=dearbaby_test postgres:16.2
sleep 5
MIGRATION_TEST_PG_DSN='postgres://postgres:test@127.0.0.1:55433/dearbaby_test?sslmode=disable' \
  go test ./internal/migrate/ -run 'TestPostgresToSQLite' -v
docker rm -f dearbaby-migrate-pg
```
Expected: 两个 PostgreSQL 用例 PASS。

- [ ] **Step 4: 提交（需用户授权）**

```bash
git add server/internal/migrate/postgres_test.go
git commit -m "test(server): rehearse records-only postgres to sqlite migration"
```

### Task 11: 文档与契约同步

**Files:**
- Modify: `docs/API-SPEC.md` §10.7.2、§10.8
- Modify: `docs/ARCHITECTURE.md` 目录树与迁移边界
- Modify: `docs/PRD.md` 运维/迁移段落（先 `grep -n "迁移" docs/PRD.md` 定位）
- Modify: `docs/superpowers/plans/2026-12-12-v1.3-private-deployment-album-stability.md` Task 7
- Modify: `docs/superpowers/specs/2026-12-14-pg-sqlite-bidirectional-migration-design.md`（若实现与设计有偏差）

- [ ] **Step 1: 修正 API-SPEC §10.7.2 时间精度**

把「固定 27 字符 UTC 微秒格式 `2006-01-02T15:04:05.000000Z`」改为：

```markdown
`TIMESTAMPTZ` → **固定 24 字符 UTC 毫秒格式 `2006-01-02T15:04:05.000Z`**（与 `server/internal/repo/sqlite.go` 的 `sqliteTimeLayout` 一致；严禁使用 `RFC3339Nano` 可变小数位，保证 `(updated_at, id)` 游标严格全序）。
```

- [ ] **Step 2: 改写 API-SPEC §10.8 的离线 CLI 条目**

把 `dear-baby migrate-pg-to-sqlite` / `dear-baby migrate-media` 条目替换为：

```markdown
- **离线 CLI（引擎中立归档）**：
  - `dearbaby-server archive export --from sqlite|postgres --dsn <dsn> --out <archive.tar.gz> [--drop-media]`
  - `dearbaby-server archive import --to sqlite|postgres --dsn <dsn> --in <archive.tar.gz> [--identity keep|adopt] [--secrets keep|strip] [--reset-admin-2fa] [--report <json>]`
  - `dearbaby-server migrate --from <backend> --from-dsn <dsn> --to <backend> --to-dsn <dsn> [--drop-media] [--identity keep|adopt] [--secrets keep|strip] [--report <json>]`
  - 归档格式 `dear-baby-archive` v1：`manifest.json`、`schema.json`、`sequences.json`、`data/<table>.jsonl`、`checksums.sha256`；时间统一 UTC 毫秒；不含任何密钥。
  - v1 只导入空目标（`families=0` 且 `admin_users=0`），不支持合并；媒体字节不在范围内，`--drop-media` 用于“只迁记录”。
  - `migrate` 是 `archive export` + `archive import` 的便捷组合，中间归档默认写临时文件。
```

- [ ] **Step 3: 修正 ARCHITECTURE 目录树**

直接删除不存在的两行：

```text
│   │   ├── migrate-pg-to-sqlite/  # PostgreSQL -> SQLite 数据迁移工具
│   │   ├── migrate-media/         # 对象存储 local <-> s3 迁移工具
```

把 `cmd/server/` 的注释改为：

```text
│   │   ├── server/                # 主程序入口（含 setup、API、Web SSR、restore/archive/migrate CLI）
```

在 `internal/` 列表中加入：

```text
│   │   ├── migrate/               # 引擎中立归档：archive export/import 与 migrate
```

- [ ] **Step 4: 更新 PRD 与 V1.3 计划 Task 7**

- `grep -n "迁移\|migrate-pg-to-sqlite" docs/PRD.md`，把“计划中的一键迁移”改为指向 `dearbaby-server migrate`，并注明 v1 仅空目标、无热迁移、媒体需另迁。
- 在 `docs/superpowers/plans/2026-12-12-v1.3-private-deployment-album-stability.md` 的 Task 7 中勾选已完成项，并写明实际命令；不要把未实现的 `migrate-media` 标为完成。

- [ ] **Step 5: 运行文档校验**

Run: `make validate-openapi`
Expected: exit 0。
Run: `make design-check`
Expected: exit 0。

- [ ] **Step 6: 提交（需用户授权）**

```bash
git add docs/API-SPEC.md docs/ARCHITECTURE.md docs/PRD.md docs/superpowers/plans/2026-12-12-v1.3-private-deployment-album-stability.md
git commit -m "docs: document bidirectional pg-sqlite archive migration"
```

---

### Task 12: 全量门禁与最终自检

**Files:**
- No code changes unless a gate fails.

- [ ] **Step 1: 服务端门禁**

```bash
cd server && go vet ./... && go test ./... && go build ./...
```
Expected: 全部通过。

- [ ] **Step 2: 仓库门禁**

```bash
make check-all
```
Expected: exit 0。若 `make check-all` 需要 Docker（迁移测试），本机无 Docker 时记录为未运行。

- [ ] **Step 3: 迁移专项**

```bash
cd server && go test ./internal/migrate/ -v
```
Expected: SQLite 用例全部 PASS；PostgreSQL 用例在 `MIGRATION_TEST_PG_DSN` 未设置时 SKIP。

- [ ] **Step 4: 需求对照自检**

逐项确认：

- [ ] PG→PG、PG→SQLite、SQLite→PG、SQLite→SQLite 四条路径都由 `Export`/`Import` 覆盖。
- [ ] 归档不含 `config.json` 或任何密钥；`includes_secret_keys=false`。
- [ ] `--drop-media` 后无 `storage_objects`/`baby_album_items`/照片表行，`babies.avatar_object_id IS NULL`，`growth_diary_entries.album_refs='[]'`。
- [ ] `--secrets strip` 清理管理员 2FA、DB 密码、存储密钥、SMTP/SMS 密文。
- [ ] `--identity keep` 不导入 `app_meta.server_id`；`adopt` 导入并在报告中提示。
- [ ] 序列按 `max(目标, 归档)` 写回。
- [ ] 导入失败整体回滚，目标保持空。
- [ ] 校验失败时不提交并返回退出码 5。

- [ ] **Step 5: 汇报**

按 `AGENTS.md` §15 汇报：改动路径与用途、实际运行的命令与输出、未运行项与原因、剩余风险（PG 微秒截断、JSONB 数值格式、SQLite `taken_month` 派生）。

---

## 自检记录

- **Spec coverage:** §5 归档格式 → Task 4；§6 CLI → Task 9；§7 表策略/`--drop-media` → Task 2/5/7；§8 序列 → Task 5/6；§9 类型映射 → Task 1/3；§10 导入规则 → Task 6/7；§11 校验与报告 → Task 6；§12 失败与恢复 → Task 6/9（退出码）；§13 安全 → Task 5（manifest 不含密钥）/Task 6（`--secrets strip`）。
- **Placeholder scan:** 所有实现步骤均给出可编译代码；测试步骤给出完整断言。唯一需要执行者先读文件再插入的是 `main.go` 的 `switch` 位置；步骤中已给出读取命令。
- **Type consistency:** `Options`、`Report`、`TableReport`、`Manifest`、`Table`、`Column`、`db`、`tableInfo` 的字段在全部任务中一致；`insertBatchSQL`、`encodeValue`、`normalizeValue`、`scanRows`、`openDB`、`writeSequence` 的签名前后一致。
