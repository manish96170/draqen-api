package authzinv

import (
	"context"
	"slices"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

type dirtyKey struct{}

// dirty is the per-transaction set: it lives on the transaction itself (db.Participating), so a commit, a rollback and a retry each start clean.
type dirty struct {
	mu     sync.Mutex
	ws     uuid.UUID
	reason string
	scopes map[Scope]bool
	users  map[uuid.UUID]bool
	ran    bool
}

func (d *dirty) add(m Mark) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ran {
		return ErrTooLate
	}
	if d.reason == "" {
		d.reason = m.Reason
	}
	for _, s := range m.Scopes {
		d.scopes[s] = true
	}
	for _, u := range m.Users {
		d.users[u] = true
	}
	return nil
}

// MarkDirty records that this transaction changed access data. Call it from every mutation of roles, cells, assignments, groups, memberships, team
// members, team tree, elevations, shares and security policy; any number of calls in one transaction give one epoch bump and one authz.invalidated event at
// commit, none on rollback. Marks kept by a rolled back savepoint stay (a wider invalidation is harmless). It returns ErrNoTxContext for a transaction
// that cannot host a commit hook (nothing would ever bump) and ErrTooLate once the hook has run.
func MarkDirty(ctx context.Context, tx db.Tx, m Mark) error {
	if !validReason(m.Reason) {
		return ErrBadReason
	}
	if len(m.Scopes) == 0 && len(m.Users) == 0 {
		return ErrNothingDirty
	}
	for _, s := range m.Scopes {
		if !s.valid() {
			return ErrBadScope
		}
	}
	if slices.Contains(m.Users, uuid.Nil) {
		return ErrBadScope
	}
	if len(m.Scopes) == 0 {
		m.Scopes = []Scope{ScopeUser}
	}
	d, err := get(ctx, tx)
	if err != nil {
		return err
	}
	return d.add(m)
}

// snapshot freezes the set and returns it in a stable order.
func (d *dirty) snapshot() (reason string, scopes []Scope, users []uuid.UUID) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ran = true
	for s := range d.scopes {
		scopes = append(scopes, s)
	}
	for u := range d.users {
		users = append(users, u)
	}
	slices.Sort(scopes)
	slices.SortFunc(users, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return d.reason, scopes, users
}

// F02-06 (member lifecycle, owners) and F02-08 (invitation accept) callers emit their own events in the same transaction, so they must call Begin
// first: the hook then runs before the events unit seals.
//
// Begin registers the commit hook now. Call it first in a transaction that may emit other events before it marks anything dirty: the hook must run
// before the events unit seals the transaction, and hooks run in registration order. An unmarked transaction does nothing at commit.
func Begin(ctx context.Context, tx db.Tx) error {
	_, err := get(ctx, tx)
	return err
}

func get(ctx context.Context, tx db.Tx) (*dirty, error) {
	p, ok := tx.(db.Participating)
	ti, tok := db.TxInfoFrom(ctx)
	if tx == nil || !ok || !tok || ti.Workspace == uuid.Nil {
		return nil, ErrNoTxContext
	}
	fresh := false
	d := p.Participant(dirtyKey{}, func() any {
		fresh = true
		return &dirty{ws: ti.Workspace, scopes: map[Scope]bool{}, users: map[uuid.UUID]bool{}}
	}).(*dirty)
	if fresh {
		p.BeforeCommit(func(c context.Context) error { return d.flush(c, tx) })
		events.From(tx)
	}
	if d.ws != ti.Workspace {
		return nil, ErrNoTxContext
	}
	return d, nil
}
