//go:build dbtest

package customers_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

func (q *reqRig) contactRow(t *testing.T, tag string) uuid.UUID {
	t.Helper()
	q.owner(t, `INSERT INTO customer_contacts (id, workspace_id, customer_id, email, status) VALUES (md5(':WS:`+tag+`')::uuid, ':WS:', '`+q.c1.String()+`', '`+tag+`@example.test', 'active')`)
	return uid2(q.ws, tag)
}

// deadlocked is true for a 40P01 victim (the retry budget is off, so a victim surfaces).
func deadlocked(err error) bool {
	return err != nil && (code(err) == "40P01" || strings.Contains(err.Error(), "40P01"))
}

// V1: create with a contact AND issues takes the contact (KS) BEFORE the issue rows (S). A holder of an issue row FOR UPDATE and then wanting the contact is the
// opposite order; with contact-first the creator waits on the CONTACT only and the other transaction proceeds.
func TestCreateLocksTheContactBeforeTheIssues(t *testing.T) {
	q := newReqRig(t, "lo1", nil)
	l := newLockRigWith(t, q.rig)
	ct := q.contactRow(t, "ct1")
	q.svc.SetTxRetry(-1)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customer_contacts WHERE id = $1 FOR UPDATE`, ct) // the contact deleter holds the contact
	var wg sync.WaitGroup
	var err error
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, err = q.svc.CreateRequest(deadline(t, q.rig), q.actor("admin"), customers.RequestCreate{CustomerRef: q.c1.String(), Body: q.body("a"), ContactID: &ct, IssueIDs: []string{q.issue(1).String()}})
	}()
	l.waiters(t, 1)
	// the creator waits for the contact; it must hold NO issue row lock yet, so a writer of the issue row proceeds without blocking
	l.exec(t, `SET LOCAL lock_timeout = '1500ms'`)
	l.exec(t, `SELECT 1 FROM issues WHERE id = $1 FOR UPDATE`, q.issue(1))
	l.exec(t, `COMMIT`)
	wg.Wait()
	if deadlocked(err) {
		t.Fatalf("deadlock: %v", err)
	}
}

// V2: the link takes the referenced customer FOR KEY SHARE BEFORE the issue, request and support locks. An updater of the customer row (a long FOR UPDATE: a customer
// writer) holds the customer; a linker must wait on the CUSTOMER with no other row locked, so a holder of the issue row is not blocked by it.
func TestLinkLocksTheCustomerBeforeIssueRequestSupport(t *testing.T) {
	q := newReqRig(t, "lo2", nil)
	l := newLockRigWith(t, q.rig)
	r := q.req(t, "admin", q.c1, "a")
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customers WHERE id = $1 FOR UPDATE`, q.c1)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = q.svc.LinkRequest(deadline(t, q.rig), q.actor("admin"), r, q.issue(1).String())
	}()
	l.waiters(t, 1)
	// the linker waits for the customer: it must hold none of the request, issue-support rows yet (NOWAIT fails at once if it does)
	l.exec(t, `SELECT 1 FROM customer_requests WHERE id = $1 FOR UPDATE NOWAIT`, r)
	l.exec(t, `SELECT 1 FROM issue_support WHERE issue_id = $1 FOR UPDATE NOWAIT`, q.issue(1))
	l.exec(t, `COMMIT`)
	wg.Wait()
}

// V3: the merge job needs EVERY issue row (source and target) locked; a hidden target WITH a support row is refused with the typed error, nothing moved.
func TestMoveRequestLinksFailsClosedWhenAnIssueRowCannotBeLocked(t *testing.T) {
	q := newReqRig(t, "lo3", nil)
	q.link(t, q.req(t, "admin", q.c1, "a"), 1)
	q.hideIssue(t, 2)
	q.owner(t, `INSERT INTO issue_support (workspace_id, issue_id, team_id) SELECT workspace_id, id, team_id FROM issues WHERE id = '`+q.issue(2).String()+`' ON CONFLICT DO NOTHING`)
	if err := q.svc.MoveRequestLinks(q.ctx, q.ws, q.issue(1), q.issue(2)); !isErr(err, customers.ErrIssueNotLockable) {
		t.Fatalf("got %v", err)
	}
	if q.ownerInt(t, `SELECT count(*) FROM customer_request_issues WHERE issue_id = $1`, q.issue(1)) != 1 {
		t.Fatal("links moved although the target could not be locked")
	}
}

// V4: two writers with OVERLAPPING issue sets create the missing support rows in ASCENDING issue id order, so neither deadlocks on the other's uncommitted insert.
func TestSupportRowsAreCreatedInAscendingOrder(t *testing.T) {
	q := newReqRig(t, "lo4", nil)
	l := newLockRigWith(t, q.rig)
	q.bulkIssues(t, 8)
	q.owner(t, `DELETE FROM issue_support`)
	// an inversion: hi is physically BEFORE lo but has the larger id (an unordered INSERT ... SELECT would insert hi first)
	var hi, lo uuid.UUID
	if err := q.ownerConn(t).QueryRow(bg, `SELECT a.id, b.id FROM issues a JOIN issues b ON a.number < b.number AND a.id > b.id AND a.title LIKE 'b%' AND b.title LIKE 'b%' LIMIT 1`).Scan(&hi, &lo); err != nil {
		t.Fatal(err)
	}
	l.exec(t, `BEGIN`)
	l.exec(t, `INSERT INTO issue_support (workspace_id, issue_id, team_id) SELECT workspace_id, id, team_id FROM issues WHERE id = $1`, lo) // uncommitted: the lower id
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _ = q.svc.RecomputeIssues(deadline(t, q.rig), q.ws, []uuid.UUID{hi, lo}) }()
	l.waiters(t, 1)
	// ascending: the writer is stuck on the LOWER id and has inserted nothing, so the higher id is still free
	l.exec(t, `SET LOCAL lock_timeout = '1s'`)
	l.exec(t, `INSERT INTO issue_support (workspace_id, issue_id, team_id) SELECT workspace_id, id, team_id FROM issues WHERE id = $1`, hi)
	l.exec(t, `COMMIT`)
	wg.Wait()
}

// liarAccess claims every issue is visible and lockable WITHOUT reading it (a port adapter that ran as a privileged role): the support-row guard is the second line.
type liarAccess struct{ team uuid.UUID }

func (l liarAccess) Visible(_ context.Context, _ db.Tx, _ reqctx.Actor, ref string) (customers.IssueInfo, bool, error) {
	id, err := uuid.Parse(ref)
	return customers.IssueInfo{ID: id, TeamID: l.team}, err == nil, nil
}

func (l liarAccess) LockVisible(ctx context.Context, tx db.Tx, a reqctx.Actor, id uuid.UUID) (customers.IssueInfo, bool, error) {
	return l.Visible(ctx, tx, a, id.String())
}

// A link of an issue this role cannot see and that has no support row: the support row cannot be created or locked, so the writer fails closed (typed), nothing written.
func TestLinkFailsClosedWhenTheSupportRowCannotBeLocked(t *testing.T) {
	var team uuid.UUID
	q := newReqRig(t, "lo7", func(o *customers.Options) {})
	if err := q.ownerConn(t).QueryRow(bg, `SELECT team_id FROM issues LIMIT 1`).Scan(&team); err != nil {
		t.Fatal(err)
	}
	q.hideIssue(t, 5)
	q.owner(t, `DELETE FROM issue_support WHERE issue_id = '`+q.issue(5).String()+`'`)
	az, ld := realAuth(q.ws, rqPpl)
	vis := visibility.NewComposerWith(az, visibility.Options{Clock: clock.System(), Snapshots: ld}, visibility.NewL1Teams(ld, nil), visibility.NewL1cOrg(nil),
		visibility.NewL2MemberType(nil, nil, nil), visibility.NewL3Permission(nil))
	svc, err := customers.New(q.h, az, vis, q.rig.entFor(), customers.PgStore{}, uuid.New, customers.Options{Ring: q.ring, Issues: liarAccess{team: team}})
	if err != nil {
		t.Fatal(err)
	}
	r := q.req(t, "admin", q.c1, "a")
	if _, err = svc.LinkRequest(q.ctx, q.actor("admin"), r, q.issue(5).String()); !isErr(err, customers.ErrIssueNotLockable) {
		t.Fatalf("got %v", err)
	}
	if q.ownerInt(t, `SELECT count(*) FROM customer_request_issues`) != 0 {
		t.Fatal("a link was written")
	}
}
