package customers

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// lockSupport is steps 0c/3 and 4 (FAIL CLOSED: every id must have a locked support row): the issue_support rows (created first when missing, the INSERT grant exists) FOR UPDATE ascending. The issue rows are
// already FOR SHARE and the request rows FOR UPDATE (service_tier_lock.go).
func (s *Service) lockSupport(ctx context.Context, tx db.Tx, ws uuid.UUID, issues []uuid.UUID) error {
	if len(issues) == 0 {
		return nil
	}
	if err := s.store.EnsureSupport(ctx, tx, ws, issues); err != nil {
		return err
	}
	held, err := s.store.LockSupport(ctx, tx, ws, issues)
	if err != nil {
		return err
	}
	for _, id := range issues {
		if !idsHave(held, id) {
			// The role cannot lock the issue row (row security hides an issue under a security level) and no support row exists to lock instead: the writer cannot
			// honour the lock order for it, so it stops BEFORE any mutation (the transaction rolls back). LANE A (QD-14/B96): the privileged read makes it lockable.
			return ErrIssueNotLockable
		}
	}
	return nil
}

// lockAllIssues takes the issue rows FOR SHARE (ascending) and fails closed unless EVERY id was locked: a row the role cannot see (row security, a security level) is
// never locked, so the lock order cannot be honoured for it and the writer stops before any mutation. LANE A (QD-14/B96): the privileged read makes it lockable.
func (s *Service) lockAllIssues(ctx context.Context, tx db.Tx, ws uuid.UUID, ids []uuid.UUID) error {
	got, err := s.store.LockIssues(ctx, tx, ws, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if !idsHave(got, id) {
			return ErrIssueNotLockable
		}
	}
	return nil
}

// recompute is RULE-25/26 in a LATER statement than the locks (fresh snapshot). It raises the missing-rate notice for a currency without a rate and hands
// the changed ids to the sync publisher (a port: PublishDenormalised does not exist on main).
func (s *Service) recompute(ctx context.Context, tx db.Tx, ws uuid.UUID, issues []uuid.UUID) ([]uuid.UUID, error) {
	issues = sortIDs(issues)
	if len(issues) == 0 {
		return nil, nil
	}
	changed, err := s.store.Rollup(ctx, tx, ws, issues)
	if err != nil {
		return nil, err
	}
	if err = s.noteDemandRates(ctx, tx, ws, issues); err != nil {
		return nil, err
	}
	if s.opt.Demand != nil && len(changed) > 0 {
		err = s.opt.Demand.PublishDemand(ctx, tx, ws, changed)
	}
	return changed, err
}

// noteDemandRates raises the FX notice only for a currency whose RATE is absent: a NULL base also means overflow (F14-U-10 stamps NULL for both).
func (s *Service) noteDemandRates(ctx context.Context, tx db.Tx, ws uuid.UUID, issues []uuid.UUID) error {
	if s.opt.Notifier == nil || s.opt.FX == nil {
		return nil
	}
	cur, err := s.store.MissingCurrencies(ctx, tx, ws, issues)
	if err != nil || len(cur) == 0 {
		return err
	}
	st, err := s.opt.FX.LoadFX(ctx, tx, ws, false)
	if err != nil {
		return err
	}
	var missing []string
	for _, c := range cur {
		if _, ok := st.Table.Rates[c]; !ok && c != st.Table.Base {
			missing = append(missing, c)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return s.opt.Notifier.MissingRates(ctx, tx, ws, missing, FXNoticeKey(ws), FXNoticeWindow)
}

// writeRetry runs a request writer, retrying in a fresh transaction when the link set grew between its pre-read and its locks.
func (s *Service) writeRetry(ctx context.Context, actor reqctx.Actor, fn func(ctx context.Context, tx db.Tx, ws uuid.UUID) error) (err error) {
	for range 3 {
		if err = s.write(ctx, actor, fn); !errors.Is(err, ErrLinksChanged) {
			return err
		}
	}
	return err
}

// demandView is the response of link and unlink: the demand block is an AGGREGATE over every customer, so it needs the same unrestricted request-read plan as
// GetIssueDemand; without it the response carries only success (what the writer named), and revenue additionally needs the unrestricted financial plan.
func (s *Service) demandView(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws, issue uuid.UUID) (LinkResult, error) {
	all, err := s.unrestricted(ctx, actor, AtomRequestRead)
	if err != nil || !all {
		return LinkResult{Success: true}, err
	}
	d, err := s.store.DemandOf(ctx, tx, ws, issue)
	if err != nil {
		return LinkResult{}, err
	}
	out, err := s.demandOut(ctx, tx, actor, ws, d)
	return LinkResult{Success: true, Demand: out}, err
}

// demandOut is the serialized demand: DemandFin only under an UNRESTRICTED customer.financial.read plan (an aggregate: a customer-scoped grant or a customer deny withholds it), else DemandBase (no revenue key by type).
func (s *Service) demandOut(ctx context.Context, q db.Querier, actor reqctx.Actor, ws uuid.UUID, d DemandRow) (any, error) {
	b := DemandBase{RequestCount: d.Requests, CustomerCount: d.Customers}
	fin, err := s.canFinancialAggregate(ctx, actor)
	if err != nil || !fin {
		return b, err
	}
	cur, err := s.baseCurrency(ctx, q, ws)
	return DemandFin{DemandBase: b, Revenue: Money{Cents: d.Revenue, Currency: cur}}, err
}
