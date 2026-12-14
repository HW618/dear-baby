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
