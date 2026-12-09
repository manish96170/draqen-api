package translation

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

// Meter is the part of the shared usage meter Budget feeds (usage.Meter has it): plan thresholds and warnings are computed there.
type Meter interface {
	Add(ctx context.Context, ws uuid.UUID, metric, dimension string, n int64)
}

// PlanLimit returns the translation.chars_per_month entitlement; limited=false means unlimited (entitlements.Limit has this shape).
type PlanLimit func(ctx context.Context, ws uuid.UUID) (limit int64, limited bool)

// Provider is what the budget needs to know about one configured provider.
type Provider struct {
	ID          string
	MonthlyCap  *int64
	HardCap     bool
	OwnEndpoint bool
}

// BudgetDeps are the collaborators of Budget; Meter may be nil.
type BudgetDeps struct {
	Ledger Ledger
	Clock  clock.Clock
	Plan   PlanLimit
	Meter  Meter
}

// Budget accounts translated characters per workspace and month (F24 8.8, RULE-6, RULE-7, RULE-21).
type Budget struct {
	d   BudgetDeps
	mu  sync.Mutex
	own map[string]string // tenantcache key -> provider id, of own-endpoint providers seen by this process
}

func NewBudget(d BudgetDeps) (*Budget, error) {
	if d.Ledger == nil || d.Clock == nil || d.Plan == nil {
		return nil, errors.New("translation: budget needs a ledger, a clock and a plan limit")
	}
	return &Budget{d: d, own: map[string]string{}}, nil
}

// Reserve holds miss characters for p before the provider call. Over a cap it returns a cost_exceeded error (extensions.cap = plan or
// provider) that wraps ErrPlanCap or ErrProviderCap. own lists the providers excluded from the plan cap. Cache hits are never refused:
// they take no reservation.
func (b *Budget) Reserve(ctx context.Context, ws uuid.UUID, p Provider, miss int64, own []string) (Reservation, error) {
	if ws == uuid.Nil || p.ID == "" || miss < 0 {
		return Reservation{}, errors.New("translation: invalid budget request")
	}
	req := ReserveRequest{WS: ws, Month: MonthStart(b.d.Clock.Now()), Provider: p.ID, Chars: miss, PlanExclude: own}
	if miss == 0 {
		return Reservation{WS: ws, Month: req.Month, Provider: p.ID}, nil
	}
	req.PlanExclude = b.exclusions(ws, p, own)
	if !p.OwnEndpoint {
		if lim, limited := b.d.Plan(ctx, ws); limited {
			req.PlanCap = &lim
		}
	}
	if p.HardCap {
		req.ProviderCap = p.MonthlyCap
	}
	res, err := b.d.Ledger.Reserve(ctx, req)
	return res, costExceeded(err)
}

func costExceeded(err error) error {
	var which string
	switch {
	case errors.Is(err, ErrPlanCap):
		which = "plan"
	case errors.Is(err, ErrProviderCap):
		which = "provider"
	default:
		return err
	}
	e := apperr.New(apperr.CodeCostExceeded, "translation.error.cost_"+which)
	e.Extensions = map[string]any{"cap": which}
	e.Cause = err
	return e
}

// Commit settles res with the outcome and adds the billed characters to the shared meter, once per request.
func (b *Budget) Commit(ctx context.Context, res Reservation, o Outcome) error {
	_, err := b.Settle(ctx, res, o)
	return err
}

// Settle is Commit that also reports whether the ledger applied the outcome. applied=false means the (provider, request id) was settled
// before and the reservation of res is still held: a caller that needs it released must use a fresh request id.
func (b *Budget) Settle(ctx context.Context, res Reservation, o Outcome) (bool, error) {
	applied, err := b.d.Ledger.Commit(ctx, res, o)
	if err != nil || !applied || b.d.Meter == nil || o.Billed <= 0 {
		return applied, err
	}
	b.d.Meter.Add(ctx, res.WS, "translation_chars", "", o.Billed)
	b.d.Meter.Add(ctx, res.WS, "translation_chars", "provider:"+res.Provider, o.Billed)
	return true, nil
}

// Release gives res back after a call that failed or was not made; failed counts a failure in the rollup.
func (b *Budget) Release(ctx context.Context, res Reservation, requestID string, failed bool) error {
	o := Outcome{RequestID: requestID}
	if failed {
		o.Failures = 1
	}
	_, err := b.d.Ledger.Commit(ctx, res, o)
	return err
}

// RecordHits rolls up a request served from the cache (or its cache-served part) for provider: no reservation, no refusal.
func (b *Budget) RecordHits(ctx context.Context, ws uuid.UUID, provider, requestID string, hits int, chars int64) error {
	res := Reservation{WS: ws, Month: MonthStart(b.d.Clock.Now()), Provider: provider}
	_, err := b.d.Ledger.Commit(ctx, res, Outcome{RequestID: requestID, Requests: 1, CacheHits: hits, CacheHitChars: chars, HitsOnly: true})
	return err
}

// exclusions is the plan-cap exclusion set: the caller's own list, p itself when it has an own endpoint, and every own-endpoint provider of
// this workspace this process has reserved for before, so the exclusion does not depend on the caller listing them every time.
func (b *Budget) exclusions(ws uuid.UUID, p Provider, own []string) []string {
	out := slices.Clone(own)
	b.mu.Lock()
	defer b.mu.Unlock()
	if p.OwnEndpoint {
		b.own[tenantcache.Key(ws, "trown", p.ID)] = p.ID
		out = append(out, p.ID)
	}
	for k, id := range b.own {
		if tenantcache.Guard(k) == nil && strings.HasPrefix(k, tenantcache.Key(ws, "trown")+":") && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
