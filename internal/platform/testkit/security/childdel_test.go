//go:build dbtest

package security

import (
	"context"
	"fmt"
	"strings"
)

const childTablesSQL = `SELECT DISTINCT c.conrelid::regclass::text FROM pg_constraint c
 WHERE c.contype = 'f' AND c.confrelid = $1 AND c.conrelid <> c.confrelid
   AND has_table_privilege('draqen_app', c.conrelid, 'DELETE')
   AND EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.conrelid AND a.attname = 'workspace_id' AND NOT a.attisdropped)
 ORDER BY 1`

// deleteWithChildren is the DELETE of t with the given WHERE clause (" WHERE workspace_id = $1" for the control, "" for the unfiltered attack). Rows of the tables that reference t (composite tenant foreign keys) are deleted by the same
// statement, because a foreign key checked at the end of the statement would otherwise refuse the control for every parent that is probed after its children
// (the probes roll back, so the children's rows are still there). The statement is built from the catalog, never from a list.
func deleteWithChildren(e env, t table, where string) string {
	rows, err := e.pool.Query(context.Background(), childTablesSQL, t.OID)
	if err != nil {
		return "DELETE FROM " + t.q() + where
	}
	defer rows.Close()
	var with []string
	for rows.Next() {
		var c string
		if rows.Scan(&c) == nil {
			with = append(with, fmt.Sprintf("d%d AS (DELETE FROM %s%s)", len(with), c, where))
		}
	}
	if len(with) == 0 {
		return "DELETE FROM " + t.q() + where
	}
	return "WITH " + strings.Join(with, ", ") + " DELETE FROM " + t.q() + where
}
