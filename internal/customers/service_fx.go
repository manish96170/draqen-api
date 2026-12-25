package customers

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var _ FXAPI = (*Service)(nil)

func (s *Service) fxReady() error {
	if s.opt.FX == nil {
		return ErrNoFXSettings
	}
	return nil
}

// fxView is THE one projection of the table, used by GET, by the body of a PUT and by the current of a 409, so they cannot disagree. canRead is the GET
// decision (customer.read, requireTierRead): without it the body keeps base, fx_version, stale and expected_version but holds no rates, no as_of and
// no missing currencies. withMissing is the stricter decision (fxMissingAllowed): missing_currencies is derived from customer rows, so it is omitted unless the actor reads
// every customer and every financial value. The rates are workspace configuration, not customer financial values.
func (s *Service) fxView(ctx context.Context, q db.Querier, ws uuid.UUID, st FXStored, canRead, withMissing bool) (FXView, error) {
	t := st.Table
	if !canRead {
		return FXView{Base: t.Base, Rates: map[string]json.Number{}, FXVersion: t.Version(), Stale: t.Stale(clock.From(ctx).Now()),
			ExpectedVersion: st.Version}, nil
	}
	v := FXView{Base: t.Base, Rates: t.RateNumbers(), FXVersion: t.Version(), Stale: t.Stale(clock.From(ctx).Now()), ExpectedVersion: st.Version}
	if withMissing {
		missing, err := s.store.FXMissing(ctx, q, ws, t.Base, t.codes(), MaxMissingCurrencies)
		if err != nil {
			return FXView{}, err
		}
		v.MissingCurrencies = missing
	}
	if t.AsOf != "" {
		v.AsOf = &t.AsOf
	}
	return v, nil
}

func (t Table) codes() []string {
	out := make([]string, 0, len(t.Rates))
	for c := range t.Rates {
		out = append(out, c)
	}
	slices.Sort(out)
	return out
}

// GetFXRates is getFxRates: customer.read. A workspace that never saved a table gets the workspace currency, no rates and no as_of.
func (s *Service) GetFXRates(ctx context.Context, actor reqctx.Actor) (out FXView, err error) {
	ws, err := wsOf(actor)
	if err != nil {
		return out, err
	}
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	if err = s.fxReady(); err != nil {
		return out, err
	}
	err = s.db.Read(reqctx.WithActor(ctx, actor), func(ctx context.Context, tx db.Querier) error {
		if err := s.requireTierRead(ctx, actor); err != nil {
			return err
		}
		st, err := s.opt.FX.LoadFX(ctx, tx, ws, false)
		if err != nil {
			return err
		}
		withMissing, err := s.fxMissingAllowed(ctx, actor)
		if err != nil {
			return err
		}
		out, err = s.fxView(ctx, tx, ws, st, true, withMissing)
		return err
	})
	return out, err
}

// fxMissingAllowed is the decision to derive missing_currencies: it counts protected customer rows (currency of rows with ARR), so it needs an
// unrestricted customer.read plan AND an unrestricted customer.financial.read plan (Plan.Trivial), else the field is omitted.
func (s *Service) fxMissingAllowed(ctx context.Context, actor reqctx.Actor) (bool, error) {
	all, err := s.unrestricted(ctx, actor, AtomRead)
	if err != nil || !all {
		return false, err
	}
	return s.canFinancialAll(ctx, actor)
}
