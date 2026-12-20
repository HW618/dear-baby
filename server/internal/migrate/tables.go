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
	"storage_objects":       true,
	"baby_album_items":      true,
	"care_record_photos":    true,
	"diary_entry_photos":    true,
	"feedback_screenshots":  true,
	"health_document_files": true,
	"upload_sessions":       true,
}

// seedTables are replaced wholesale on import instead of merged.
var seedTables = map[string]bool{
	"vaccine_catalog":   true,
	"milestone_catalog": true,
	"platform_settings": true,
	"app_flags":         true,
}

// jsonColumns marks SQLite TEXT columns that hold JSON, because SQLite has no
// JSON column type to introspect.
var jsonColumns = map[string]map[string]ColumnKind{
	"care_records":         {"detail_payload": KindJSON, "tags": KindJSONArray},
	"vaccine_catalog":      {"dose_schedule_months": KindJSON},
	"vaccine_records":      {"detail_payload": KindJSON},
	"platform_settings":    {"value": KindJSON},
	"audit_logs":           {"metadata": KindJSON},
	"baby_album_items":     {"tags": KindJSONArray},
	"growth_diary_entries": {"album_refs": KindJSONArray},
}

// kindOverrides pins columns whose SQLite declared type cannot express the
// canonical type. DATE columns are TEXT in SQLite.
var kindOverrides = map[string]map[string]ColumnKind{
	"babies":               {"birthday": KindDate, "expected_birthday": KindDate},
	"vaccine_records":      {"scheduled_date": KindDate, "actual_date": KindDate},
	"growth_diary_entries": {"entry_date": KindDate},
	"health_documents":     {"document_date": KindDate},
	// Non-UUID *_id columns: keep as text despite the id/_id UUID pin.
	"audit_logs":             {"target_id": KindText},
	"ops_requests":           {"target_id": KindText},
	"member_oauth_bindings":  {"app_id": KindText, "open_id": KindText, "union_id": KindText},
}

// boolColumns lists the PostgreSQL BOOLEAN columns, which SQLite declares as
// INTEGER ... CHECK (col IN (0,1)). SQLite cannot introspect that back to a
// boolean, so the canonical kind is pinned here; otherwise a PG export writes
// false/true while a SQLite re-export writes 0/1 and the per-table checksums
// diverge. Keep this in sync with BOOLEAN columns in server/migrations/*.up.sql.
var boolColumns = map[string]map[string]bool{
	"admin_users":           {"twofa_enabled": true, "force_twofa_setup": true, "must_change_password": true},
	"app_releases":          {"is_current": true},
	"babies":                {"is_default": true, "is_archived": true},
	"baby_album_items":      {"is_favorite": true, "is_deleted": true},
	"backup_jobs":           {"include_media": true},
	"care_records":          {"is_backfill": true, "is_deleted": true},
	"db_connection_configs": {"pending_restart": true, "is_active": true},
	"families":              {"allow_mutual_edit": true},
	"growth_diary_entries":  {"is_deleted": true},
	"growth_measurements":   {"is_deleted": true},
	"health_documents":      {"is_deleted": true},
	"invite_tokens":         {"is_revoked": true},
	"members":               {"must_change_password": true, "is_active": true},
	"milestone_catalog":     {"is_enabled": true},
	"storage_configs":       {"is_active": true, "use_path_style": true},
	"vaccine_catalog":       {"is_free": true, "is_enabled": true},
	"vaccine_records":       {"is_free": true, "is_custom": true, "is_deleted": true},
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
