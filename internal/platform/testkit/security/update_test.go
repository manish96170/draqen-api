//go:build dbtest

package security

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// updColSQL picks, from the catalogue, a column the app role may really UPDATE: not workspace_id, not a primary key column, not generated.
// A table where the app holds UPDATE only on other columns (jobs) is attacked through that column; a probe on workspace_id would be refused
// by the column privilege whatever the policy says.
const updColSQL = `SELECT a.attname FROM pg_attribute a WHERE a.attrelid = $1 AND a.attnum > 0 AND NOT a.attisdropped AND a.attgenerated = ''
 AND a.attname <> 'workspace_id' AND has_column_privilege(a.attrelid, a.attnum, 'UPDATE')
 AND NOT EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = a.attrelid AND i.indisprimary AND a.attnum = ANY (i.indkey)) ORDER BY a.attnum LIMIT 1`

const wsUpdSQL = `SELECT has_column_privilege($1::oid, 'workspace_id', 'UPDATE')`

// updateProbe: the own-workspace control UPDATE must affect at least one row (the probe can succeed), then tenant B must affect none of
// tenant A's rows and no more than its own. A table where the app role holds no UPDATE on any such column is reported as privilege-denied
// and is never counted as update-tested. The move of a row to another workspace is a separate probe, run only where workspace_id is updatable.
func updateProbe(e env, t table, wantA, wantB int, bad func(string, ...any), did func(string)) {
	var col string
	err := e.pool.QueryRow(context.Background(), updColSQL, t.OID).Scan(&col)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			bad("update column lookup failed (%s)", state(err))
		}
		did("update-denied")
	} else {
		set := "UPDATE " + t.q() + " SET " + ident(col) + " = " + ident(col)
		n, err := affected(e, wsA, set)
		if err != nil || n < 1 {
			bad("own-workspace control update of %s affected %d rows of %d (%s): the update probe cannot succeed", col, n, wantA, state(err))
			return
		}
		if n > int64(wantA) {
			bad("own-workspace update of %s touched %d rows, the workspace owns %d", col, n, wantA)
		}
		did("update")
		if n, err := affected(e, wsB, set+" WHERE workspace_id = $1", wsA); (err != nil && state(err) != "42501") || n != 0 {
			bad("tenant B updated %d rows of tenant A through %s (%s)", n, col, state(err))
		}
		if n, err := affected(e, wsB, set); (err != nil && state(err) != "42501") || n > int64(wantB) {
			bad("tenant B updated %d rows with no filter through %s, owns %d (%s)", n, col, wantB, state(err))
		}
	}
	var mayMove bool
	if e.pool.QueryRow(context.Background(), wsUpdSQL, t.OID).Scan(&mayMove) == nil && mayMove && wantB > 0 {
		did("update-move")
		if _, err := affected(e, wsB, "UPDATE "+t.q()+" SET workspace_id = $1 WHERE workspace_id = $2", wsA, wsB); state(err) != "42501" {
			bad("moving a row to another tenant was not refused by WITH CHECK (%s)", state(err))
		}
	}
}

// ownerCount reads, as the owner and under the workspace context, how many rows the workspace has in the table. It is the proof that a seed
// stored something: the definer call or the app role may report success and store nothing. The testkit hides the text of an owner error,
// so the count (at most 9999) travels in the SQLSTATE of the exception, U0000 to U9999.
func ownerCount(e env, t table, ws string) (int, error) {
	err := ownerAs(e, ws, fmt.Sprintf(`DO $$ BEGIN RAISE EXCEPTION 'count' USING ERRCODE = 'U' || lpad(least(9999, (SELECT count(*) FROM %s WHERE workspace_id = '%s'))::text, 4, '0'); END $$`, t.q(), ws))
	if s := state(err); len(s) == 5 && s[0] == 'U' {
		return strconv.Atoi(s[1:])
	}
	return 0, fmt.Errorf("owner count failed (%s)", state(err))
}

// confirmSeed: after a successful seed the workspace must own more rows than before, whichever path wrote them.
func confirmSeed(e env, t table, ws string, prev map[string]int, bad func(string, ...any)) bool {
	n, err := ownerCount(e, t, ws)
	if err != nil || n <= prev[ws] {
		bad("seed reported success but no row for workspace %s (owner count %d -> %d, %v)", ws[:2], prev[ws], n, err)
		return false
	}
	prev[ws] = n
	return true
}
