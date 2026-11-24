package visibility

import (
	"context"
	"fmt"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

// Degrade thresholds of 01 4.4: above them id sets move into a temp table joined instead of inline arrays.
const (
	MaxClauses = 24
	MaxSetIDs  = 500
)

type setRow struct {
	k   int
	ids []uuid.UUID
}

// sets hands out id-set predicates. Degraded, every set is a row group k of one temp table (ws, k, id) created ON COMMIT DROP by flush;
// the predicate always carries the constant workspace id.
type sets struct {
	degraded bool
	name     string
	rows     []setRow
}

func uuidStrings(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

// in returns the renderer of "col IN set".
func (s *sets) in(ids []uuid.UUID, ws uuid.UUID) func(col string, b *sqlb.Builder) string {
	if !s.degraded {
		strs := uuidStrings(ids)
		return func(col string, b *sqlb.Builder) string { return col + " = ANY(" + b.Arg(strs) + "::uuid[])" }
	}
	k := len(s.rows) + 1
	s.rows = append(s.rows, setRow{k, ids})
	return func(col string, b *sqlb.Builder) string {
		return col + " IN (SELECT v.id FROM " + s.name + " v WHERE v.ws = " + b.Arg(ws.String()) + "::uuid AND v.k = " + strconv.Itoa(k) + ")"
	}
}

// needsDegrade is true above 24 clauses or when any inline id set exceeds 500 ids.
func needsDegrade(clauses int, sizes ...int) bool {
	if clauses > MaxClauses {
		return true
	}
	for _, n := range sizes {
		if n > MaxSetIDs {
			return true
		}
	}
	return false
}

// flush creates and fills the temp table; only a real transaction (db.Tx) may host it, because ON COMMIT DROP outside one drops it at once.
func (s *sets) flush(ctx context.Context, q db.Querier, ws uuid.UUID) error {
	if !s.degraded || len(s.rows) == 0 {
		return nil
	}
	if _, err := q.Exec(ctx, "CREATE TEMP TABLE "+pgx.Identifier{s.name}.Sanitize()+" (ws uuid NOT NULL, k int NOT NULL, id uuid NOT NULL, PRIMARY KEY (ws, k, id)) ON COMMIT DROP"); err != nil {
		return fmt.Errorf("visibility: temp table: %w", err)
	}
	var data [][]any
	for _, r := range s.rows {
		for _, id := range r.ids {
			data = append(data, []any{ws.String(), r.k, id.String()})
		}
	}
	if _, err := q.CopyFrom(ctx, pgx.Identifier{s.name}, []string{"ws", "k", "id"}, pgx.CopyFromRows(data)); err != nil {
		return fmt.Errorf("visibility: temp table fill: %w", err)
	}
	return nil
}

// canTemp reports whether q is a transaction that can host the temp table.
func canTemp(q db.Querier) bool { _, ok := q.(db.Tx); return ok }
