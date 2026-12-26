//go:build dbtest

package article_test

import (
	"sort"
	"testing"
)

// events lists the events of the workspace (type, and the new status of a status change) as a count per entry.
func (r *rig) events(t *testing.T, ws interface{ String() string }) map[string]int {
	t.Helper()
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
		t.Fatal(err)
	}
	rows, err := cn.Query(bg, `SELECT type || CASE WHEN type = 'kb_article.status_changed' THEN ':' || (envelope #>> '{payload,to}') ELSE '' END, count(*)
FROM outbox WHERE type LIKE 'kb_article.%' AND type <> 'kb_article.created' GROUP BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var k string
		var n int
		if err = rows.Scan(&k, &n); err != nil {
			t.Fatal(err)
		}
		out[k] = n
	}
	return out
}

func delta(prev, now map[string]int) []string {
	var out []string
	for k, n := range now {
		for i := prev[k]; i < n; i++ {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
