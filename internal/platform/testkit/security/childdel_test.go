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
	// the closure of the referencing tables, eight levels deep (a level is deleted with its issues, which are deleted with their merge rows): the statement is built from the catalog, never from a list
	seen := map[string]bool{t.q(): true}
	level := []uint32{t.OID}
	var with []string
	for depth := 0; depth < 8 && len(level) > 0; depth++ {
		var next []uint32
		for _, oid := range level {
			rows, err := e.pool.Query(context.Background(), childTablesSQL, oid)
			if err != nil {
				continue
			}
			var names []string
			for rows.Next() {
				var c string
				if rows.Scan(&c) == nil {
					names = append(names, c)
				}
			}
			rows.Close()
			for _, c := range names {
				if seen[c] {
					continue
				}
				seen[c] = true
				with = append(with, fmt.Sprintf("d%d AS (DELETE FROM %s%s)", len(with), c, where))
				var coid uint32
				if e.pool.QueryRow(context.Background(), `SELECT $1::regclass::oid`, c).Scan(&coid) == nil {
					next = append(next, coid)
				}
			}
		}
		level = next
	}
	if len(with) == 0 {
		return "DELETE FROM " + t.q() + where
	}
	return "WITH " + strings.Join(with, ", ") + " DELETE FROM " + t.q() + where
}
