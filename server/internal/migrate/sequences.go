package migrate

import (
	"context"
	"errors"
	"fmt"

	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/jackc/pgx/v5"
)

func readSequences(ctx context.Context, q rowReader, backend Backend) (map[string]int64, error) {
	out := make(map[string]int64, len(sequenceNames))
	if backend == BackendSQLite {
		for _, name := range sequenceNames {
			var v int64
			err := q.QueryRow(ctx, `SELECT current_value FROM sequences WHERE name = $1`, name).Scan(&v)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, fmt.Errorf("source sequences row %q is missing", name)
			}
			if err != nil {
				return nil, err
			}
			out[name] = v
		}
		return out, nil
	}
	for _, name := range sequenceNames {
		var last int64
		var called bool
		if err := q.QueryRow(ctx, fmt.Sprintf(`SELECT last_value, is_called FROM %s`, quoteIdent(name))).Scan(&last, &called); err != nil {
			return nil, fmt.Errorf("read sequence %s: %w", name, err)
		}
		if called {
			out[name] = last
		} else {
			// Spec §8: an uncalled PostgreSQL sequence holds last-1 in use.
			out[name] = last - 1
		}
	}
	return out, nil
}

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
	// The sequence relation itself carries last_value/is_called; pg_sequence does
	// not. Confirm the relation exists in the public schema first so a missing
	// sequence is reported as an unready target rather than a raw SQL error.
	var exists bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM pg_class c
			JOIN pg_sequence s ON s.seqrelid = c.oid
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE c.relname = $1 AND n.nspname = 'public'
		)`, name).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%w: postgres sequence %s missing", ErrTargetNotReady, name)
	}
	var last int64
	var called bool
	if err := tx.QueryRow(ctx, `SELECT last_value, is_called FROM public.`+quoteIdent(name)).Scan(&last, &called); err != nil {
		return fmt.Errorf("read sequence %s: %w", name, err)
	}
	current := last
	if !called {
		// Spec §8: an uncalled PostgreSQL sequence holds last-1 in use.
		current = last - 1
	}
	// Never rewind a sequence the target already advanced: inferior numbers
	// would be handed out again. Only advance when the target lags the archive.
	if current >= value {
		return nil
	}
	// name is a fixed allowlist entry, so schema-qualifying it is safe.
	_, err := tx.Exec(ctx, `SELECT setval($1::regclass, $2, true)`, "public."+name, value)
	return err
}
