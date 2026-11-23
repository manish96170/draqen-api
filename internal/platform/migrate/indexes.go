package migrate

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// ErrInvalidIndex: a concurrently built index exists but is INVALID (a failed or interrupted build).
var ErrInvalidIndex = fmt.Errorf("migrate: index is INVALID after CREATE INDEX CONCURRENTLY")

// createdIndexes returns the quoted, optionally schema-qualified names of the indexes the file builds with
// CREATE [UNIQUE] INDEX CONCURRENTLY [IF NOT EXISTS] name. An unnamed index cannot be checked and is not listed.
func createdIndexes(stmts []string) []string {
	var out []string
	for _, src := range stmts {
		res, err := sqlscan.Scan(src)
		if err != nil || len(res.Stmts) != 1 {
			continue
		}
		t := res.Stmts[0].Toks
		i := 0
		for _, w := range []string{"create", "unique", "index", "concurrently", "if", "not", "exists"} {
			if i < len(t) && t[i].Is(w) {
				i++
			} else if w == "create" || w == "index" || w == "concurrently" {
				i = -1
				break
			}
		}
		if i < 0 || i >= len(t) || t[i].Is("on") {
			continue
		}
		var id pgx.Identifier
		for ; i < len(t) && (t[i].Kind == sqlscan.Word || t[i].Kind == sqlscan.Ident); i += 2 {
			id = append(id, t[i].Text)
			if i+1 >= len(t) || t[i+1].Text != "." {
				break
			}
		}
		if len(id) > 0 {
			out = append(out, id.Sanitize())
		}
	}
	return out
}

const invalidSQL = `SELECT NOT i.indisvalid FROM pg_index i WHERE i.indexrelid = to_regclass($1)`

// invalidIndex reports whether the named index exists and is INVALID.
func (s *PgStore) invalidIndex(ctx context.Context, name string) (bool, error) {
	var bad bool
	err := s.c.QueryRow(ctx, invalidSQL, name).Scan(&bad)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	return bad, err
}

// DropInvalidIndexes drops each listed index that exists and is INVALID, so a repaired file rebuilds it for real.
func (s *PgStore) DropInvalidIndexes(ctx context.Context, names []string) error {
	for _, n := range names {
		bad, err := s.invalidIndex(ctx, n)
		if err != nil {
			return err
		}
		if bad {
			if _, err := s.c.Exec(ctx, "DROP INDEX CONCURRENTLY "+n); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *PgStore) verifyIndexes(ctx context.Context, f File) error {
	for _, n := range createdIndexes(f.Up) {
		bad, err := s.invalidIndex(ctx, n)
		if err != nil {
			return stepErr(f, err)
		}
		if bad {
			return fmt.Errorf("%w: %s@%d %s", ErrInvalidIndex, f.Module, f.Version, f.Name)
		}
	}
	return nil
}
