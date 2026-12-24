//go:build dbtest

package customers_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// P2-2: every fail-closed branch of lockAllIssues and lockSupport, each with ONE of three issues unlockable, returns ErrIssueNotLockable and leaves links, requests and
// demand exactly as they were. The unlockable issue is hidden by a security level (the app role cannot lock its row); "norow" also deletes its support row.
type closedCase struct {
	name  string
	norow bool // the hidden issue has no support row (lockSupport fails) instead of having one (lockAllIssues fails)
	liar  bool // the issue port claims the hidden issue is visible and lockable (a privileged adapter): the support-row guard is the second line
	prep  func(t *testing.T, q *reqRig, r uuid.UUID)
	run   func(q *reqRig, r uuid.UUID) error
}

func (q *reqRig) state(t *testing.T) string {
	return q.stored(t) + "|" + q.ownerStr(t, `SELECT coalesce(string_agg(request_id::text || issue_id::text, ',' ORDER BY request_id, issue_id), '') FROM customer_request_issues`) +
		"|" + q.ownerStr(t, `SELECT coalesce(string_agg(id::text || coalesce(deleted_at::text, '-') || version, ',' ORDER BY id), '') FROM customer_requests`)
}

func closedCases() []closedCase {
	return []closedCase{
		{name: "delete lockAllIssues", run: func(q *reqRig, r uuid.UUID) error { return q.svc.DeleteRequest(q.ctx, q.actor("admin"), r) }},
		{name: "delete lockSupport", norow: true, run: func(q *reqRig, r uuid.UUID) error { return q.svc.DeleteRequest(q.ctx, q.actor("admin"), r) }},
		{name: "restore lockAllIssues", prep: func(t *testing.T, q *reqRig, r uuid.UUID) {
			q.owner(t, `UPDATE customer_requests SET deleted_at = now()`)
		},
			run: func(q *reqRig, r uuid.UUID) error {
				_, err := q.svc.RestoreRequest(q.ctx, q.actor("admin"), r)
				return err
			}},
		{name: "restore lockSupport", norow: true, prep: func(t *testing.T, q *reqRig, r uuid.UUID) {
			q.owner(t, `UPDATE customer_requests SET deleted_at = now()`)
		},
			run: func(q *reqRig, r uuid.UUID) error {
				_, err := q.svc.RestoreRequest(q.ctx, q.actor("admin"), r)
				return err
			}},
		{name: "merge lockAllIssues", run: func(q *reqRig, r uuid.UUID) error { return q.svc.MoveRequestLinks(q.ctx, q.ws, q.issue(1), q.issue(2)) }},
		{name: "merge lockSupport", norow: true, run: func(q *reqRig, r uuid.UUID) error { return q.svc.MoveRequestLinks(q.ctx, q.ws, q.issue(1), q.issue(2)) }},
		{name: "recompute lockAllIssues", run: func(q *reqRig, r uuid.UUID) error {
			return q.svc.RecomputeIssues(q.ctx, q.ws, []uuid.UUID{q.issue(1), q.issue(2), q.issue(3)})
		}},
		{name: "recompute lockSupport", norow: true, run: func(q *reqRig, r uuid.UUID) error {
			return q.svc.RecomputeIssues(q.ctx, q.ws, []uuid.UUID{q.issue(1), q.issue(2), q.issue(3)})
		}},
		{name: "create lockSupport", norow: true, liar: true, run: func(q *reqRig, r uuid.UUID) error {
			_, err := q.svc.CreateRequest(q.ctx, q.actor("admin"), customers.RequestCreate{CustomerRef: q.c2.String(), Body: q.body("n"),
				IssueIDs: []string{q.issue(1).String(), q.issue(2).String(), q.issue(3).String()}})
			return err
		}},
		{name: "link lockSupport", norow: true, liar: true, run: func(q *reqRig, r uuid.UUID) error {
			_, err := q.svc.LinkRequest(q.ctx, q.actor("admin"), r, q.issue(2).String())
			return err
		}},
		{name: "unlink lockSupport", norow: true, liar: true, run: func(q *reqRig, r uuid.UUID) error {
			_, err := q.svc.UnlinkRequest(q.ctx, q.actor("admin"), r, q.issue(2).String())
			return err
		}},
	}
}

func TestFailClosedBranchesLeaveStateUntouched(t *testing.T) {
	cases := closedCases()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q := newReqRig(t, "fc"+itoaT(len(c.name))+c.name[:2], nil)
			r := q.req(t, "admin", q.c1, "a")
			q.link(t, r, 1)
			q.link(t, r, 2)
			q.link(t, r, 3)
			if c.prep != nil {
				c.prep(t, q, r)
			}
			q.hideIssue(t, 2)
			if c.norow {
				q.owner(t, `DELETE FROM issue_support WHERE issue_id = '`+q.issue(2).String()+`'`)
			}
			if c.liar {
				q.liarSvc(t)
			}
			before := q.state(t)
			if err := c.run(q, r); !isErr(err, customers.ErrIssueNotLockable) {
				t.Fatalf("got %v, want ErrIssueNotLockable", err)
			}
			if after := q.state(t); after != before {
				t.Fatalf("a refused write changed state\n before %.300s\n after  %.300s", before, after)
			}
		})
	}
}

// liarSvc swaps the rig's service for one whose issue port reports every issue visible and lockable.
func (q *reqRig) liarSvc(t *testing.T) {
	t.Helper()
	var team uuid.UUID
	if err := q.ownerConn(t).QueryRow(bg, `SELECT team_id FROM issues LIMIT 1`).Scan(&team); err != nil {
		t.Fatal(err)
	}
	az, ld := realAuth(q.ws, rqPpl)
	vis := visibility.NewComposerWith(az, visibility.Options{Clock: clock.System(), Snapshots: ld}, visibility.NewL1Teams(ld, nil), visibility.NewL1cOrg(nil),
		visibility.NewL2MemberType(nil, nil, nil), visibility.NewL3Permission(nil))
	svc, err := customers.New(q.h, az, vis, q.rig.entFor(), customers.PgStore{}, uuid.New, customers.Options{Ring: q.ring, Issues: liarAccess{team: team}})
	if err != nil {
		t.Fatal(err)
	}
	q.svc = svc
}
