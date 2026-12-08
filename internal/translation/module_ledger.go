package translation

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Cap refusals of the ledger. Budget turns them into a coded cost_exceeded error (429).
var (
	ErrPlanCap     = errors.New("translation: plan character limit reached")
	ErrProviderCap = errors.New("translation: provider monthly cap reached")
)

// MonthStart is the first day (UTC) of the month of t: the usage window of translation_usage.
func MonthStart(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// ReserveRequest asks for Chars of budget in one month window. A nil cap is not enforced. PlanCap is checked against the characters of
// every provider of the month except those in PlanExclude (providers with a workspace-owned endpoint, RULE-6); ProviderCap against
// Provider alone (RULE-7).
type ReserveRequest struct {
	WS          uuid.UUID
	Month       time.Time
	Provider    string
	Chars       int64
	PlanCap     *int64
	ProviderCap *int64
	PlanExclude []string
}

// Reservation is budget held by one provider call until Commit.
type Reservation struct {
	WS       uuid.UUID
	Month    time.Time
	Provider string
	Chars    int64
}

// Outcome closes a reservation and feeds the usage rollup of translation_usage. RequestID makes Commit idempotent: the same (workspace,
// request, provider) is applied once. Billed is what the provider billed; the chars counter moves by Billed minus the reserved chars, so a
// failed call (Billed 0, Failures 1) gives the whole reservation back.
type Outcome struct {
	RequestID     string
	Billed        int64
	Requests      int
	CacheHits     int
	CacheHitChars int64
	Failures      int
	// HitsOnly marks the rollup of the cache-served part of a request (Budget.RecordHits); it takes no reservation.
	HitsOnly   bool
	CostMicros *int64
}

// Ledger is the storage behind Budget. Both calls run in the tenant context of the workspace.
type Ledger interface {
	// Reserve adds Chars to the month counters if, and only if, no cap is exceeded by that, in one atomic step. It returns ErrPlanCap or ErrProviderCap.
	Reserve(ctx context.Context, r ReserveRequest) (Reservation, error)
	// Commit settles res and rolls the outcome up. applied is false when the same request was already committed for this provider.
	Commit(ctx context.Context, res Reservation, o Outcome) (applied bool, err error)
}

// DedupeKey is the idempotency key of one Commit. Cache-hit rollups (HitsOnly) and the close of a reservation (commit, failure or release,
// which share one key) are applied once each per (provider, request): a request with hits and misses records both, and a reservation
// that was settled is never settled again. A retry after a release needs a new request id.
func (o Outcome) DedupeKey(res Reservation) string {
	kind := "close"
	if o.HitsOnly {
		kind = "hit"
	}
	return res.Provider + "/" + o.RequestID + "/" + kind
}
