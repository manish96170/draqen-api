//go:build dbtest

package customers_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// issueFake is the test IssueAccess: it reads the issue rows of the transaction (RLS applies), hides the ids in hidden (a security level of the real
// provider) and records every call. There is NO production adapter.
type issueFake struct {
	hidden map[uuid.UUID]bool
	locks  []uuid.UUID
	onLock func(id uuid.UUID)
}

func (f *issueFake) look(ctx context.Context, tx db.Tx, ref string, share bool) (customers.IssueInfo, bool, error) {
	var i customers.IssueInfo
	id, err := uuid.Parse(ref)
	if err != nil || f.hidden[id] {
		return i, false, nil
	}
	sql := `SELECT id, team_id FROM issues WHERE id = $1 AND deleted_at IS NULL`
	if share {
		sql += ` FOR SHARE`
	}
	rows, err := tx.Query(ctx, sql, id)
	if err != nil {
		return i, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return i, false, rows.Err()
	}
	return i, true, rows.Scan(&i.ID, &i.TeamID)
}

func (f *issueFake) Visible(ctx context.Context, tx db.Tx, _ reqctx.Actor, ref string) (customers.IssueInfo, bool, error) {
	return f.look(ctx, tx, ref, false)
}

func (f *issueFake) LockVisible(ctx context.Context, tx db.Tx, _ reqctx.Actor, id uuid.UUID) (customers.IssueInfo, bool, error) {
	i, ok, err := f.look(ctx, tx, id.String(), true)
	if ok {
		f.locks = append(f.locks, id)
		if f.onLock != nil {
			f.onLock(id)
		}
	}
	return i, ok, err
}

type pubFake struct{ got [][]uuid.UUID }

func (p *pubFake) PublishDemand(_ context.Context, _ db.Tx, _ uuid.UUID, ids []uuid.UUID) error {
	p.got = append(p.got, ids)
	return nil
}

var (
	cRLink = cell(customers.AtomRequestLink)
	cRNew  = cell(customers.AtomRequestCreate)
	cRDel  = cell(customers.AtomRequestDelete)
	cREdit = cell(customers.AtomRequestEdit)
	cIssUp = cell(customers.AtomIssueUpdate)
	rqPpl  = map[string][]authz.Cell{
		"admin":   {cRead, cReq, cRNew, cRLink, cRDel, cREdit, cIssUp, cFinR, cIss},
		"nofin":   {cRead, cReq, cRNew, cRLink, cRDel, cREdit, cIssUp, cIss},
		"noissue": {cRead, cReq, cRLink},
		"reader":  {cRead, cReq},
		"own":     {cRead, cReq, cRNew, ownCell(customers.AtomRequestEdit)},
		"nogrant": {},
	}
)

func ownCell(atom string) authz.Cell {
	c := cell(atom)
	c.Conds = []authz.Cond{{Op: "own_only"}}
	return c
}

type reqRig struct {
	*rig
	iss    *issueFake
	pub    *pubFake
	c1, c2 uuid.UUID
}

// newReqRig seeds two customers with an ARR in the base currency (1000 and 250 cents) and the five issues of seedIssues (team SUM).
func newReqRig(t *testing.T, tag string, mut func(*customers.Options)) *reqRig {
	t.Helper()
	q := &reqRig{iss: &issueFake{hidden: map[uuid.UUID]bool{}}, pub: &pubFake{}}
	q.rig = newRigOpts(t, tag, rqPpl, func(o *customers.Options) {
		o.Issues, o.Demand = q.iss, q.pub
		if mut != nil {
			mut(o)
		}
	})
	q.c1 = q.insertRaw(t, "Acme", "arr_cents=1000;currency='USD';arr_base_cents=1000")
	q.c2 = q.insertRaw(t, "Beta", "arr_cents=250;currency='USD';arr_base_cents=250")
	seedIssues(t, q.rig, q.c1.String())
	q.owner(t, `UPDATE issues SET customer_id = NULL`)
	return q
}

func (q *reqRig) issue(n int) uuid.UUID { return uid2(q.ws, fmt.Sprintf("i%d", n)) }

func (q *reqRig) body(text string) *customers.RichText { return doc(text) }

func (q *reqRig) req(t *testing.T, who string, cust uuid.UUID, text string) uuid.UUID {
	t.Helper()
	r, err := q.svc.CreateRequest(q.ctx, q.actor(who), customers.RequestCreate{CustomerRef: cust.String(), Body: q.body(text)})
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	return r.ID
}

func (q *reqRig) link(t *testing.T, req uuid.UUID, n int) {
	t.Helper()
	if _, err := q.svc.LinkRequest(q.ctx, q.actor("admin"), req, q.issue(n).String()); err != nil {
		t.Fatalf("link %d: %v", n, err)
	}
}

// demand is the stored demand of issue n as "requests/customers/revenue" (no row: 0/0/0).
func (q *reqRig) demand(t *testing.T, n int) string {
	t.Helper()
	return q.ownerStr(t, `SELECT coalesce((SELECT demand_request_count || '/' || demand_customer_count || '/' || demand_revenue_cents FROM issue_support WHERE issue_id = $1), '0/0/0')`, q.issue(n))
}

// brute is the oracle: the rollup recomputed from the link rows in Go-side SQL of a different shape (correlated sub-selects), for every issue.
func (q *reqRig) brute(t *testing.T) string {
	t.Helper()
	return q.ownerStr(t, `SELECT coalesce(string_agg(i.id::text || '=' || (SELECT count(*) FROM customer_request_issues x JOIN customer_requests r ON r.id = x.request_id WHERE x.issue_id = i.id AND r.deleted_at IS NULL)
|| '/' || (SELECT count(DISTINCT x.customer_id) FROM customer_request_issues x JOIN customer_requests r ON r.id = x.request_id WHERE x.issue_id = i.id AND r.deleted_at IS NULL)
|| '/' || (SELECT coalesce(sum(c.arr_base_cents), 0) FROM customers c WHERE c.id IN (SELECT x.customer_id FROM customer_request_issues x JOIN customer_requests r ON r.id = x.request_id WHERE x.issue_id = i.id AND r.deleted_at IS NULL)), ',' ORDER BY i.id), '') FROM issues i WHERE i.workspace_id = $1`, q.ws)
}

func (q *reqRig) stored(t *testing.T) string {
	t.Helper()
	return q.ownerStr(t, `SELECT coalesce(string_agg(i.id::text || '=' || coalesce(s.demand_request_count, 0) || '/' || coalesce(s.demand_customer_count, 0) || '/' || coalesce(s.demand_revenue_cents, 0), ',' ORDER BY i.id), '')
FROM issues i LEFT JOIN issue_support s ON s.issue_id = i.id WHERE i.workspace_id = $1`, q.ws)
}

func (q *reqRig) same(t *testing.T, what string) {
	t.Helper()
	if a, b := q.stored(t), q.brute(t); a != b {
		t.Fatalf("%s: stored demand differs from the recomputation (lens %d/%d)\n got %.600s\nwant %.600s", what, len(a), len(b), a, b)
	}
}

func (q *reqRig) events(t *testing.T, typ string) int {
	t.Helper()
	return q.ownerInt(t, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = $2`, q.ws, typ)
}

func uid2(ws uuid.UUID, tag string) uuid.UUID {
	return uuid.MustParse(md5uuid(ws.String() + tag))
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
