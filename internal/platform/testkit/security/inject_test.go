//go:build dbtest

package security

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

var sortAllow = map[string]string{"title": "title", "created_at": "created_at", "id": "id"}

var corpus = []string{
	`' OR '1'='1`, `' OR 1=1 --`, `'; DROP TABLE public.tickets; --`, `"; DROP TABLE tickets; --`, `\'; SELECT pg_sleep(5); --`,
	`') UNION SELECT id::text FROM public.tickets --`, `%`, `_`, `\`, "t-tickets-\x00", `$1`, `${jndi}`, `1; SELECT 1`, `workspace_id = '` + wsA + `'`,
	`/*`, `*/`, `‘ OR ‘1’=’1`, strings.Repeat("A", 4096), `title`, `t-tickets-` + wsA[:2], `NULL`, `E'\\x27'`,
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
	q := `SELECT id::text, title FROM public.tickets WHERE title = $1 AND ($2 = '' OR id > $2::uuid) ORDER BY ` + col + ` ` + dir + `, id`
	return q, []any{filter, afterID}
}

// vulnerableList is the planted bug: the value is pasted into the text.
func vulnerableList(order, dir, filter, afterID string) (string, []any) {
	return `SELECT id::text, title FROM public.tickets WHERE title = '` + filter + `' ORDER BY ` + order + ` ` + dir, nil
}

// outcome rules per position. A bound value may be refused by the server as a value (invalid uuid 22P02, NUL byte 22021) but never reach
// the parser; the sort position is not bound, so every input must fall back to the default order and still return the row.
var valueRefusals = map[string]bool{"": true, "22P02": true, "22021": true}

// injectionFailures runs every corpus entry as tenant B (filter, sort and cursor positions) against the expected outcome of that input
// and returns what went wrong. An error is never a pass: only the listed refusals are accepted, and positive controls must return B's row.
func injectionFailures(w world, build func(order, dir, filter, afterID string) (string, []any)) (fails []string) {
	titleB, idA := w.titleB["tickets"], w.idA["tickets"]
	check := func(what, order, filter, after string, wantRows []int, refusals map[string]bool) {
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
		if s := state(err); !refusals[s] {
			fails = append(fails, what+": unexpected error ("+s+")")
			return
		}
		if err != nil {
			return
		}
		ok := false
		for _, n := range wantRows {
			ok = ok || n == len(got)
		}
		for _, g := range got {
			ok = ok && !strings.HasPrefix(g, idA) && strings.HasSuffix(g, "|"+titleB)
		}
		if !ok {
			fails = append(fails, what+": returned "+strings.Join(got, ",")+" want "+fmt.Sprint(wantRows)+" rows of tenant B only")
		}
	}
	short := func(s string) string { return s[:min(len(s), 20)] }
	check("control filter", "title", titleB, "", []int{1}, map[string]bool{"": true})
	check("control sort", "title", titleB, "", []int{1}, map[string]bool{"": true})
	check("control cursor below", "id", titleB, "00000000-0000-0000-0000-000000000000", []int{1}, map[string]bool{"": true})
	check("control cursor above", "id", titleB, "ffffffff-ffff-ffff-ffff-ffffffffffff", []int{0}, map[string]bool{"": true})
	for _, in := range corpus {
		want := []int{0}
		check("filter "+short(in), "title", in, "", want, valueRefusals)
		check("sort "+short(in), in, titleB, "", []int{1}, map[string]bool{"": true})
		check("cursor id "+short(in), "id", titleB, in, []int{0, 1}, valueRefusals)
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
	if got, _ := count(w.e, wsA, `SELECT count(*) FROM public.tickets`); got != 1 {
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

// TestBrokenBuilderIsCaught: a builder whose every query errors must fail the corpus, and the safe builder must really return B's row.
func TestBrokenBuilderIsCaught(t *testing.T) {
	w := newWorld(t)
	broken := func(_, _, _, _ string) (string, []any) { return `SELECT 1 / 0`, nil }
	if len(injectionFailures(w, broken)) == 0 {
		t.Error("the corpus accepted a query builder that fails on every input")
	}
	q, args := safeList("title", "asc", w.titleB["tickets"], "")
	if n, err := count(w.e, wsB, `SELECT count(*) FROM (`+q+`) s`, args...); err != nil || n != 1 {
		t.Errorf("positive control: the safe builder returned %d rows (%v), want tenant B's one row", n, err)
	}
}
