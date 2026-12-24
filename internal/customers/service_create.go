package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// slugProbes is how many candidates one create tries before it gives up (a name that collides 200 times is a data problem, not a race).
const slugProbes = 200

// Create is createCustomer (RULE-1 to RULE-3, RULE-6). It needs customer.create; the financial fields (arr_cents, currency, contract_*) also
// need customer.financial.edit (403 with the paths). The row, its events and the version commit together; creators of one workspace are serialized
// by an advisory lock, under which the limit, the name and the slug are checked (the unique indexes stay the safety net).
func (s *Service) Create(ctx context.Context, actor reqctx.Actor, in CreateInput) (out View, err error) {
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	in, err = ValidateCreate(in)
	if err != nil {
		return out, err
	}
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		out, err = s.create(ctx, tx, actor, ws, in)
		return err
	})
	return out, err
}

func financialPaths(in CreateInput) (p []string) {
	for _, f := range []struct {
		n  string
		is bool
	}{{"arr_cents", in.ARRCents != nil}, {"currency", in.Currency != nil}, {"contract_plan", in.ContractPlan != nil},
		{"contract_start", in.ContractStart != nil}, {"contract_end", in.ContractEnd != nil}} {
		if f.is {
			p = append(p, f.n)
		}
	}
	return p
}

func (s *Service) create(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, in CreateInput) (View, error) {
	if err := s.authz.Require(ctx, actor, AtomCreate, rowScope(uuid.Nil), false); err != nil {
		return View{}, err
	}
	if err := s.mayRead(ctx, actor); err != nil {
		return View{}, err
	}
	if err := s.requireFinancialEdit(ctx, actor, uuid.Nil, financialPaths(in)); err != nil {
		return View{}, err
	}
	if err := s.lockFXShared(ctx, tx, ws, in.ARRCents != nil); err != nil { // lock order step 0
		return View{}, err
	}
	if err := s.store.LockTiers(ctx, tx, ws); err != nil { // lock order step 1 (service_tier_lock.go): a create reads the default tier
		return View{}, err
	}
	if err := s.lockTierRow(ctx, tx, ws, in.TierID); err != nil { // step 2: the tier row (S) BEFORE the creators' lock (step 3)
		return View{}, err
	}
	if err := s.store.LockCreate(ctx, tx, ws); err != nil {
		return View{}, err
	}
	c, err := s.build(ctx, tx, ws, in)
	if err != nil {
		return View{}, err
	}
	n, err := s.store.CountCounted(ctx, tx, ws)
	if err != nil {
		return View{}, err
	}
	if err = s.ent.CheckLimit(ctx, ws, LimitKey, n, 1); err != nil {
		return View{}, err
	}
	out, ok, err := s.store.Insert(ctx, tx, c)
	if err != nil {
		return View{}, err
	}
	if !ok {
		return View{}, NameTaken()
	}
	if err = s.withDomain(ctx, tx, &out); err != nil {
		return View{}, err
	}
	v, err := s.respond(ctx, tx, actor, out) // every read before the first emit (lock order: audit.write is step 6)
	if err != nil {
		return View{}, err
	}
	return v, emitAll(ctx, tx, []events.Event{EventCustomerCreated(out, "api")})
}
