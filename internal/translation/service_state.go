package translation

import (
	"context"
	"errors"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/translation/providers"
)

var (
	errTimeout = errors.New("translation: provider timed out")
	errQuota   = errors.New("translation: provider quota exceeded")
)

// spend is the budget of one provider within one call: reserved once, before the first call to that provider, settled once at the end.
type spend struct {
	once   sync.Once
	res    Reservation
	ok     bool
	billed int64
	failed int
}

// state is what the segments of one call share: the reservations, the refusals and the failure classes seen. It holds no text.
type state struct {
	j   *job
	est int64
	own []string

	mu      sync.Mutex
	sp      map[string]*spend
	down    map[string]bool
	capErr  error
	hardErr error
	quota   bool
	timeout bool
}

func newState(j *job, est int64) *state {
	st := &state{j: j, est: est, sp: map[string]*spend{}, down: map[string]bool{}}
	for _, r := range j.refs {
		if r.Budget.OwnEndpoint {
			st.own = append(st.own, r.Budget.ID)
		}
	}
	return st
}

func (st *state) spendFor(r ProviderRef) *spend {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.sp[r.Budget.ID] == nil {
		st.sp[r.Budget.ID] = &spend{}
	}
	return st.sp[r.Budget.ID]
}

// reserve holds the estimated characters for r before its first call (RULE-6, RULE-7). A cap refusal is remembered and returned; the
// next provider may still serve (a provider with its own endpoint is outside the plan cap).
func (st *state) reserve(ctx context.Context, r ProviderRef) error {
	sp := st.spendFor(r)
	var err error
	sp.once.Do(func() {
		sp.res, err = st.j.s.d.Budget.Reserve(ctx, st.j.ws, r.Budget, st.est, st.own)
		sp.ok = err == nil
		if err != nil {
			st.refuse(err)
		}
	})
	if err == nil && !sp.ok {
		return errCapRefused
	}
	return err
}

var errCapRefused = errors.New("translation: budget refused")

func (st *state) refuse(err error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	var ae *apperr.Error
	switch {
	case errors.As(err, &ae) && ae.Code == apperr.CodeCostExceeded:
		if st.capErr == nil {
			st.capErr = err
		}
	case st.hardErr == nil:
		st.hardErr = err
	}
}

func (st *state) isDown(r ProviderRef) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.down[r.Budget.ID]
}

// fail records a failed provider call by class; it never keeps the error text.
func (st *state) fail(r ProviderRef, err error, c providers.Class) {
	sp := st.spendFor(r)
	st.mu.Lock()
	defer st.mu.Unlock()
	sp.failed++
	switch c {
	case providers.ClassAuth, providers.ClassQuota, providers.ClassBadLang, providers.ClassUnsupported:
		st.down[r.Budget.ID] = true
	}
	st.quota = st.quota || c == providers.ClassQuota
	st.timeout = st.timeout || errors.Is(err, context.DeadlineExceeded)
}

func (st *state) bill(r ProviderRef, n int64) {
	sp := st.spendFor(r)
	st.mu.Lock()
	sp.billed += n
	st.mu.Unlock()
}

// total is the billed characters of the call.
func (st *state) total() int64 {
	st.mu.Lock()
	defer st.mu.Unlock()
	var n int64
	for _, sp := range st.sp {
		n += sp.billed
	}
	return n
}

// settle commits or releases every reservation, also after a cancel (a held reservation would otherwise count against the cap for the
// rest of the month). The ledger id is fresh per call, so a client's request id can never make a settle a no-op; if the ledger still
// reports applied=false that is an invariant breach: it is counted and the reservation is released under another id.
func (st *state) settle(ctx context.Context) error {
	ctx = context.WithoutCancel(ctx)
	st.mu.Lock()
	defer st.mu.Unlock()
	var first error
	for _, sp := range st.sp {
		if !sp.ok {
			continue
		}
		o := Outcome{RequestID: st.j.ledgerID, Billed: sp.billed, Requests: 1}
		if sp.billed == 0 {
			o = Outcome{RequestID: st.j.ledgerID}
			if sp.failed > 0 {
				o.Failures = 1
			}
		}
		applied, err := st.j.s.d.Budget.Settle(ctx, sp.res, o)
		if err == nil && !applied {
			st.j.s.degraded.Add(1)
			o.RequestID, o.Requests = ids.New().String(), 0
			applied, err = st.j.s.d.Budget.Settle(ctx, sp.res, o)
			if err == nil && !applied {
				st.j.s.degraded.Add(1)
			}
		}
		if err != nil && first == nil {
			first = err
		}
	}
	return first
}
