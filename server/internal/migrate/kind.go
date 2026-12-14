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
