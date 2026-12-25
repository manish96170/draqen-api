package visibility

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

type fakeTx struct{ *fakeQ }

func (fakeTx) OnCommit(func(context.Context)) {}
func (fakeTx) Raw() pgx.Tx                    { return nil }

var _ db.Tx = fakeTx{}

func manyTeams(n int) []team {
	ts := []team{{id: tm2, private: true}}
	for i := 0; i < n; i++ {
		ts = append(ts, team{id: nid(5000 + i)})
	}
	return ts
}

func TestDegradeAboveFiveHundredIDs(t *testing.T) {
	a := arche("developer")
	for _, n := range []int{500, 501} {
		c, _ := newTestComposer(t, newWorld(archetypes()), "org")
		q := &fakeQ{teams: manyTeams(n)}
		got, err := c.Compose(txCtx(q, usr(a.n), epA), fakeTx{q}, Request{Actor: a.actor(), Atom: "issue.read", Entity: "issue", Alias: "i", Mode: List})
		if err != nil {
			t.Fatal(err)
		}
		s, args := toSQL(t, got)
		temp := strings.Contains(s, "IN (SELECT v.id FROM _vis_")
		if temp != (n > MaxSetIDs) || strings.Contains(s, "ANY") == temp {
			t.Fatalf("%d ids: temp=%v\n%s", n, temp, s)
		}
		if temp {
			if len(q.execs) != 1 || !strings.Contains(q.execs[0], "ON COMMIT DROP") || q.copied != n || !strings.Contains(s, "v.ws = $2::uuid AND v.k = 1") || len(args) != 2 {
				t.Fatalf("%v copied=%d %s", q.execs, q.copied, s)
			}
		} else if len(q.execs) != 0 {
			t.Fatal("no temp table below the threshold")
		}
	}
}

func TestDegradeAboveTwentyFourClauses(t *testing.T) {
	var cells []authz.Cell
	for i := 0; i < 25; i++ {
		cells = append(cells, authz.Cell{Atom: "issue.read", Effect: "allow", ScopeType: "project", ScopeID: nid(900 + i)})
	}
	w := newWorld(archetypes())
	w.ws.Roles = append(w.ws.Roles, authz.Role{ID: nid(19), MemberType: "internal", Cells: cells})
	w.actors[usr(3)].BaseRoleID = nid(19)
	c, _ := newTestComposer(t, w, "org")
	for _, tx := range []bool{true, false} {
		q := &fakeQ{teams: baseTeams()}
		var qq db.Querier = q
		if tx {
			qq = fakeTx{q}
		}
		a := arche("developer")
		got, err := c.Compose(txCtx(q, usr(a.n), epA), qq, Request{Actor: a.actor(), Atom: "issue.read", Entity: "issue", Alias: "i", Mode: List})
		if !tx {
			if !errors.Is(err, ErrNoTemp) || got.pred.core != nil {
				t.Fatalf("outside a transaction a large predicate must fail, not widen: %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if s, _ := toSQL(t, got); !strings.Contains(s, "_vis_") || q.copied != 27 {
			t.Fatalf("copied=%d\n%s", q.copied, s)
		}
	}
}

func TestTempTableNamesAreUniquePerCompose(t *testing.T) {
	c, _ := newTestComposer(t, newWorld(archetypes()), "org")
	a, seen := arche("developer"), map[string]bool{}
	for i := 0; i < 3; i++ {
		q := &fakeQ{teams: manyTeams(600)}
		got, _ := c.Compose(txCtx(q, usr(a.n), epA), fakeTx{q}, Request{Actor: a.actor(), Atom: "issue.read", Entity: "issue", Alias: "i", Mode: List})
		s, _ := toSQL(t, got)
		name := s[strings.Index(s, "_vis_"):][:8]
		if seen[name] {
			t.Fatal("table name reused")
		}
		seen[name] = true
	}
	_ = uuid.Nil
}
