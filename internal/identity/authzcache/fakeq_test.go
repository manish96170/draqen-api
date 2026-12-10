package authzcache

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var errFake = errors.New("fake: query failed")

// fakeWS is the state of one workspace in fakeQ. Rows are the values the Scan calls of the loader expect, in column order.
type fakeWS struct {
	status             string
	roles              int64
	roleRows, cellRows [][]any
	teamRows           [][]any
	users              map[uuid.UUID]*fakeUser
}

type fakeUser struct {
	status, memberStatus, memberType string
	subject                          int64
	role                             uuid.UUID
	owner                            bool
	exp                              *time.Time
	groups                           []uuid.UUID
	asg                              []asgRow
}

type asgRow struct {
	id, role uuid.UUID
	exp      *time.Time
	group    *uuid.UUID
}

// fakeQ answers the statements of the loader from memory and counts them by label; hook runs before each answer (outside the lock).
type fakeQ struct {
	mu    sync.Mutex
	ws    map[uuid.UUID]*fakeWS
	calls map[string]int
	hook  func(label string, ws uuid.UUID)
	fail  map[string]error
}

func newFakeQ() *fakeQ {
	return &fakeQ{ws: map[uuid.UUID]*fakeWS{}, calls: map[string]int{}, fail: map[string]error{}}
}

var labels = map[string]string{probeSQL: "probe", rolesSQL: "roles", cellsSQL: "cells", teamsSQL: "teams", memberSQL: "member", groupsSQL: "groups", assignmentsSQL: "assign"}

func (f *fakeQ) count(label string) int { f.mu.Lock(); defer f.mu.Unlock(); return f.calls[label] }

func (f *fakeQ) with(ws uuid.UUID, fn func(w *fakeWS)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f.ws[ws])
}

func (f *fakeQ) rows(label string, args []any) ([][]any, error) {
	ws, _ := args[0].(uuid.UUID)
	if f.hook != nil {
		f.hook(label, ws)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[label]++
	if err := f.fail[label]; err != nil {
		return nil, err
	}
	w := f.ws[ws]
	if w == nil {
		return nil, nil
	}
	switch label {
	case "probe":
		u := w.users[args[1].(uuid.UUID)]
		var sub int64
		var ust string
		if u != nil {
			sub, ust = u.subject, u.status
		}
		return [][]any{{w.status, w.roles, sub, ust}}, nil
	case "roles":
		return w.roleRows, nil
	case "cells":
		return w.cellRows, nil
	case "teams":
		return w.teamRows, nil
	}
	return w.userRows(label, args), nil
}

func (w *fakeWS) userRows(label string, args []any) [][]any {
	u := w.users[args[1].(uuid.UUID)]
	if u == nil || u.memberStatus == "" {
		return nil
	}
	switch label {
	case "member":
		role := u.role
		return [][]any{{u.memberType, u.memberStatus, &role, (*uuid.UUID)(nil), (*uuid.UUID)(nil), u.exp, u.owner}}
	case "groups":
		var out [][]any
		for _, g := range u.groups {
			out = append(out, []any{g})
		}
		return out
	}
	var out [][]any
	now := args[2].(time.Time)
	for _, a := range u.asg {
		if a.exp == nil || a.exp.After(now) {
			out = append(out, []any{a.id, a.role, "workspace", (*uuid.UUID)(nil), (*string)(nil), "direct", a.exp, a.group})
		}
	}
	return out
}

func (f *fakeQ) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	r, err := f.rows(labels[sql], args)
	if err != nil {
		return nil, err
	}
	return &fakeRows{rows: r, i: -1}, nil
}

func (f *fakeQ) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	r, err := f.rows(labels[sql], args)
	if err == nil && len(r) == 0 {
		err = pgx.ErrNoRows
	}
	if err != nil {
		return rowErr{err}
	}
	return rowVals{r[0]}
}

func (f *fakeQ) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errFake
}
func (f *fakeQ) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults { return nil }
func (f *fakeQ) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, errFake
}

var _ db.Querier = (*fakeQ)(nil)
