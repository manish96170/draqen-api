//go:build dbtest

package customers_test

import (
	"context"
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
		"nolink":  {cRead, cReq, cRNew, cIssUp, cIss},
		"writer":  {cRead, cRNew, cREdit, cRDel, cIssUp, cRLink},
	}
)

func ownCell(atom string) authz.Cell {
	c := cell(atom)
	c.Conds = []authz.Cond{{Op: "own_only"}}
	return c
}

type reqRig struct {
	*rig
	iss     *issueFake
	svcOnly *customers.Service // the service of the last shapeSvc (a per-persona service over the same database)
	pub     *pubFake
	c1, c2  uuid.UUID
}

// newReqRig seeds two customers with an ARR in the base currency (1000 and 250 cents) and the five issues of seedIssues (team SUM).
func newReqRig(t *testing.T, tag string, mut func(*customers.Options)) *reqRig {
	t.Helper()
	return newReqRigP(t, tag, nil, mut)
}

// newReqRigP is newReqRig with extra personas (a persona named like a default one replaces it).
func newReqRigP(t *testing.T, tag string, extra map[string][]authz.Cell, mut func(*customers.Options)) *reqRig {
	t.Helper()
	pp := map[string][]authz.Cell{}
	for k, v := range rqPpl {
		pp[k] = v
	}
	for k, v := range extra {
		pp[k] = v
	}
	q := &reqRig{iss: &issueFake{hidden: map[uuid.UUID]bool{}}, pub: &pubFake{}}
	q.rig = newRigOpts(t, tag, pp, func(o *customers.Options) {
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
