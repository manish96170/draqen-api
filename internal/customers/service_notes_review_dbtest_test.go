//go:build dbtest

package customers_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

func scopedOwn(atom string, customer uuid.UUID) authz.Cell {
	c := scoped(atom, customer)
	c.Conds = []authz.Cond{{Op: "own_only"}}
	return c
}

func scopedPeople(a uuid.UUID) map[string][]authz.Cell {
	return map[string][]authz.Cell{
		"all":    {cRead, cEdit, cNew, nManage, pRead},
		"am":     {scoped(customers.AtomRead, a), scoped(customers.AtomEdit, a), scoped(customers.AtomNoteManage, a), pRead},
		"amown":  {scoped(customers.AtomRead, a), scopedOwn(customers.AtomNoteManage, a), pRead},
		"readnm": {cRead, scoped(customers.AtomNoteManage, a)},
	}
}

func seedAB(t *testing.T, r *rig, a, b uuid.UUID) {
	r.owner(t, `INSERT INTO customers (id, workspace_id, name, slug) VALUES ('`+a.String()+`', ':WS:', 'Alpha', 'alpha'), ('`+b.String()+`', ':WS:', 'Beta', 'beta')`)
}

// P1: the note decision (scope, note.manage, author, own_only) is taken BEFORE the customer lock: an actor who is refused never waits on the lock.
func TestRefusedNoteWritersNeverWaitOnTheCustomerLock(t *testing.T) {
	a, b := uid("nl/a"), uid("nl/b")
	l := newLockRigWith(t, newRig(t, "nlock", scopedPeople(a)))
	r := l.r
	seedAB(t, r, a, b)
	mine, err := r.svc.CreateNote(r.ctx, r.actor("all"), customers.NoteCreate{Ref: "alpha", Body: doc("theirs")})
	if err != nil {
		t.Fatal(err)
	}
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customers WHERE workspace_id = $1 AND id = ANY($2) FOR UPDATE`, r.ws, []uuid.UUID{a, b})
	defer l.exec(t, `ROLLBACK`)
	nf, fb := string(apperr.CodeNotFound), string(apperr.CodeForbidden)
	cases := map[string]struct {
		tag, want string
		run       func(ctx context.Context, tag string) error
	}{
		"no read on the customer": {"am", nf, func(ctx context.Context, tag string) error {
			_, err := r.svc.CreateNote(ctx, r.actor(tag), customers.NoteCreate{Ref: "beta", Body: doc("x")})
			return err
		}},
		"read but note.manage scoped elsewhere": {"readnm", fb, func(ctx context.Context, tag string) error {
			_, err := r.svc.CreateNote(ctx, r.actor(tag), customers.NoteCreate{Ref: "beta", Body: doc("x")})
			return err
		}},
		"own_only on another author's note": {"amown", fb, func(ctx context.Context, tag string) error {
			_, err := r.svc.UpdateNote(ctx, r.actor(tag), customers.NoteUpdate{Ref: "alpha", NoteID: mine.ID, Body: doc("y")})
			return err
		}},
		"own_only delete of another author's note": {"amown", fb, func(ctx context.Context, tag string) error {
			return r.svc.DeleteNote(ctx, r.actor(tag), customers.NoteRef{Ref: "alpha", NoteID: mine.ID})
		}},
	}
	for name, tc := range cases {
		ctx, cancel := context.WithTimeout(r.ctx, 5*time.Second)
		err := tc.run(ctx, tc.tag)
		cancel()
		if code(err) != tc.want {
			t.Errorf("%s: want %s without waiting, got %v", name, tc.want, err)
		}
	}
}

// P1: the requested reference is resolved again on the locked row: a slug that moves during the lock wait never changes the old customer.
func TestSlugMovedDuringTheLockWaitIsNotFound(t *testing.T) {
	a, b := uid("sm/a"), uid("sm/b")
	r := newRig(t, "slugmove", scopedPeople(a))
	seedAB(t, r, a, b)
	p := r.project(t, "Gamma", "")
	n, err := r.svc.CreateNote(r.ctx, r.actor("all"), customers.NoteCreate{Ref: "alpha", Body: doc("keep")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.svc.LinkProject(r.ctx, r.actor("all"), customers.LinkInput{Ref: "alpha", ProjectID: p}); err != nil {
		t.Fatal(err)
	}
	move := `UPDATE customers SET slug = 'alpha-old' WHERE id = '` + a.String() + `'; UPDATE customers SET slug = 'alpha' WHERE id = '` + b.String() + `'`
	ops := map[string]func() error{
		"create": func() error {
			_, err := r.svc.CreateNote(r.ctx, r.actor("all"), customers.NoteCreate{Ref: "alpha", Body: doc("x")})
			return err
		},
		"update": func() error {
			_, err := r.svc.UpdateNote(r.ctx, r.actor("all"), customers.NoteUpdate{Ref: "alpha", NoteID: n.ID, Body: doc("changed")})
			return err
		},
		"delete": func() error {
			return r.svc.DeleteNote(r.ctx, r.actor("all"), customers.NoteRef{Ref: "alpha", NoteID: n.ID})
		},
		"link": func() error {
			_, err := r.svc.LinkProject(r.ctx, r.actor("all"), customers.LinkInput{Ref: "alpha", ProjectID: r.project(t, "Delta", "")})
			return err
		},
		"unlink": func() error { return r.svc.UnlinkProject(r.ctx, r.actor("all"), "alpha", p) },
	}
	for name, op := range ops {
		r.owner(t, `UPDATE customers SET slug = 'tmp-x' WHERE id = '`+b.String()+`'; UPDATE customers SET slug = 'alpha' WHERE id = '`+a.String()+`'; UPDATE customers SET slug = 'beta' WHERE id = '`+b.String()+`'`)
		r.svc.SetAfterRead(func() { r.owner(t, move) })
		if err := op(); code(err) != string(apperr.CodeNotFound) {
			t.Errorf("%s: want 404, got %v", name, err)
		}
	}
	r.svc.SetAfterRead(nil)
	if k := r.ownerInt(t, `SELECT (SELECT count(*) FROM customer_notes WHERE deleted_at IS NULL AND body_text = 'keep') + 10 * (SELECT count(*) FROM customer_notes) + 100 * (SELECT count(*) FROM customer_projects)`); k != 1+10+100 {
		t.Errorf("a refused call wrote: %d", k)
	}
}

// P2: out-of-scope and post-lock recheck, with scoped grants: identical 404 bodies for missing, deleted and out-of-scope customers.
func TestScopedNoteActorsGetIdenticalNotFound(t *testing.T) {
	a, b := uid("sc/a"), uid("sc/b")
	r := newRig(t, "nscoped", scopedPeople(a))
	seedAB(t, r, a, b)
	gone := r.insertRaw(t, "Gone", "deleted_at=now()")
	var first string
	for i, ref := range []string{"beta", b.String(), gone.String(), uuid.NewString()} {
		_, e1 := r.svc.CreateNote(r.ctx, r.actor("am"), customers.NoteCreate{Ref: ref, Body: doc("x")})
		_, e2 := r.svc.ListNotes(r.ctx, r.actor("am"), customers.NoteListQuery{Ref: ref})
		e3 := r.svc.DeleteNote(r.ctx, r.actor("am"), customers.NoteRef{Ref: ref, NoteID: uuid.New()})
		for _, e := range []error{e1, e2, e3} {
			if code(e) != string(apperr.CodeNotFound) {
				t.Fatalf("%s: %v", ref, e)
			}
		}
		if i > 0 && i < 4 && problem(t, e1) != first && ref != "beta" && ref != b.String() {
			t.Errorf("%s differs from the out-of-scope body", ref)
		}
		if i == 0 {
			first = problem(t, e1)
		}
	}
	n, err := r.svc.CreateNote(r.ctx, r.actor("am"), customers.NoteCreate{Ref: "alpha", Body: doc("ok")})
	if err != nil {
		t.Fatal(err)
	}
	r.svc.SetAfterRead(func() { r.owner(t, `UPDATE customers SET deleted_at = now() WHERE id = '`+a.String()+`'`) })
	err = r.svc.DeleteNote(r.ctx, r.actor("am"), customers.NoteRef{Ref: "alpha", NoteID: n.ID})
	if code(err) != string(apperr.CodeNotFound) || r.ownerInt(t, `SELECT count(*) FROM customer_notes WHERE deleted_at IS NOT NULL`) != 0 {
		t.Errorf("post-lock deleted customer: %v", err)
	}
}
