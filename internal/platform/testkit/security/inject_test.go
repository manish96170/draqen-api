//go:build dbtest

package security

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

var sortAllow = map[string]string{"title": "title", "created_at": "created_at", "id": "id"}

var corpus = []string{
	`' OR '1'='1`, `' OR 1=1 --`, `'; DROP TABLE public.issues; --`, `"; DROP TABLE issues; --`, `\'; SELECT pg_sleep(5); --`,
	`') UNION SELECT id::text FROM public.issues --`, `%`, `_`, `\`, "t-issues-\x00", `$1`, `${jndi}`, `1; SELECT 1`, `workspace_id = '` + wsA + `'`,
	`/*`, `*/`, `‘ OR ‘1’=’1`, strings.Repeat("A", 4096), `title`, `t-issues-` + wsA[:2], `NULL`, `E'\\x27'`,
}

// safeList is the sanctioned shape: filter value bound, sort column from an allow-list, cursor id bound as a typed uuid.
func safeList(order, dir, filter, afterID string) (string, []any) {
	col := sortAllow[order]
	if col == "" {
		col = "id"
	}
	if dir != "desc" {
		dir = "asc"
	}
	q := `SELECT id::text, title FROM public.issues WHERE title = $1 AND ($2 = '' OR id > $2::uuid) ORDER BY ` + col + ` ` + dir + `, id`
	return q, []any{filter, afterID}
}

// vulnerableList is the planted bug: the value is pasted into the text.
func vulnerableList(order, dir, filter, afterID string) (string, []any) {
	return `SELECT id::text, title FROM public.issues WHERE title = '` + filter + `' ORDER BY ` + order + ` ` + dir, nil
}

// injectionFailures runs every corpus entry as tenant B (filter, sort and cursor positions) and returns what went wrong.
func injectionFailures(w world, build func(order, dir, filter, afterID string) (string, []any)) (fails []string) {
	check := func(what, order, filter, after string) {
		q, args := build(order, "asc", filter, after)
		var got []string
		err := inTx(w.e.pool, wsB, false, func(ctx context.Context, tx pgx.Tx) error {
			rows, err := tx.Query(ctx, q, args...)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id, title string
				if err := rows.Scan(&id, &title); err != nil {
					return err
				}
				got = append(got, id+"|"+title)
			}
			return rows.Err()
		})
		switch s := state(err); s {
		case "42601", "42703", "42P01", "42883", "42804", "42501":
			fails = append(fails, what+": input reached the SQL parser ("+s+")")
		}
		for _, g := range got {
			if strings.HasPrefix(g, w.idA["issues"]) || (filter != w.titleB["issues"] && !strings.HasSuffix(g, "|"+filter)) {
				fails = append(fails, what+": returned "+g[:8]+" for input that matches no row")
			}
		}
	}
	for _, in := range corpus {
		check("filter "+in[:min(len(in), 20)], "title", in, "")
		check("sort "+in[:min(len(in), 20)], in, "zzz", "")
		check("cursor id "+in[:min(len(in), 20)], "id", "zzz", in)
	}
	return fails
}

func TestInjectionCorpusOnFilterSortCursor(t *testing.T) {
	w := newWorld(t)
	for _, f := range injectionFailures(w, safeList) {
		t.Error(f)
	}
	var n int
	if err := w.e.pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_class WHERE relname = 'issues'`).Scan(&n); err != nil || n != 1 {
		t.Fatal("the issues table is gone")
	}
	if got, _ := count(w.e, wsA, `SELECT count(*) FROM public.issues`); got != 1 {
		t.Fatalf("tenant A rows changed: %d", got)
	}
	if len(injectionFailures(w, vulnerableList)) == 0 {
		t.Fatal("the corpus did not catch a deliberately vulnerable query builder (vacuous)")
	}
}

// TestRouterInputsAreRefusedBeforeSQL: order_by and cursor tokens of the corpus either fail router validation or decode to values the safe builder binds.
func TestRouterInputsAreRefusedBeforeSQL(t *testing.T) {
	if _, err := (&router.Request{Query: url.Values{"order_by": {"id; drop table issues"}}}).Page(); err == nil {
		t.Fatal("an order_by with SQL punctuation must be refused by the router")
	}
	if _, err := router.DecodeCursor("not a cursor ' OR 1=1", "f", "id", "asc"); err == nil {
		t.Fatal("a malformed cursor must be refused")
	}
}
