package groups

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Atoms of the group operations (F02 section 6, catalogue: group.manage implies group.read).
const (
	atomGroupRead   = "group.read"
	atomGroupManage = "group.manage"
)

// Service is the groups service. Callers open the tenant transaction (db.WithTx with the actor in ctx) and pass it; the workspace is the actor's.
// Every method authorizes the actor itself. The plan entitlement `groups` and the groups.max cap are checked by the route and the caller.
type Service struct {
	store  Store
	events Events
	gate   authz.Authorizer
	inv    Invalidator
	grants GrantChecker
}

// New builds the service; a nil grants is DenyGrants (fail closed).
func New(st Store, ev Events, gate authz.Authorizer, inv Invalidator, grants GrantChecker) (*Service, error) {
	if st == nil || ev == nil || gate == nil || inv == nil {
		return nil, ErrBadDeps
	}
	if grants == nil {
		grants = DenyGrants{}
	}
	return &Service{store: st, events: ev, gate: gate, inv: inv, grants: grants}, nil
}

// sameTx is db.SameTx; a unit test with a fake transaction replaces it.
var sameTx = db.SameTx

// tenant returns the actor of ctx after checking that tx is the transaction the DB layer opened for that actor's workspace and that it can write.
func tenant(ctx context.Context, tx db.Querier, write bool) (reqctx.Actor, error) {
	a, ok := reqctx.ActorFrom(ctx)
	if !ok || a.WorkspaceID == uuid.Nil {
		return reqctx.Actor{}, ErrNoActor
	}
	ti, ok := db.TxInfoFrom(ctx)
	if !ok || ti.Workspace != a.WorkspaceID || !sameTx(ti.Q, tx) || (write && !ti.Writes) {
		return reqctx.Actor{}, ErrTenantMismatch
	}
	return a, nil
}

// begin is the start of every mutation: tenant check, group.manage, then the invalidation hook is registered before the first event is staged.
func (s *Service) begin(ctx context.Context, tx db.Tx) (reqctx.Actor, error) {
	a, err := tenant(ctx, tx, true)
	if err != nil {
		return a, err
	}
	if err := s.gate.Require(ctx, a, atomGroupManage, authz.Scope{}, false); err != nil {
		return a, err
	}
	return a, s.inv.Begin(ctx, tx)
}

func bad(path, code string) error {
	return &FieldError{Path: path, Code: code, Message: path + " " + code}
}

func cleanName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n < 1 || n > maxName {
		return "", bad("name", "length")
	}
	return s, nil
}

func cleanDesc(p *string) (*string, error) {
	if p == nil {
		return nil, nil
	}
	s := strings.TrimSpace(*p)
	if utf8.RuneCountInString(s) > maxDesc {
		return nil, bad("description", "length")
	}
	if s == "" {
		return nil, nil
	}
	return &s, nil
}

func cleanType(t string) (string, error) {
	switch t {
	case "":
		return MemberInternal, nil
	case MemberInternal, MemberCustomer, MemberGuest:
		return t, nil
	}
	return "", bad("member_type", "invalid")
}
