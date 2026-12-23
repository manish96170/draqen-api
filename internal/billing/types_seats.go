package billing

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Seats is a seat quantity in hundredths of a seat (the numeric(10,2) of seat_snapshots and billing_events). Integer arithmetic keeps the
// weighted policy and every true-up exact: there is no float in any money path. Seats have no limit: nothing here caps a quantity.
type Seats int64

// SeatUnit is one whole seat.
const SeatUnit Seats = 100

// Float is the two-decimal value used in event payloads.
func (s Seats) Float() float64 { return float64(s) / 100 }

// Seat policies (RULE-16).
const (
	PolicyAllActiveHumans = "all_active_humans"
	PolicyInternalOnly    = "internal_only"
	PolicyWeighted        = "weighted"
)

// True-up bases (instance_config billing.trueup_basis).
const (
	BasisEOD  = "eod"
	BasisPeak = "peak"
)

// billing_events kinds written by the seat ledger.
const (
	KindSeatAdded       = "seat_added"
	KindSeatRemoved     = "seat_removed"
	KindSeatSuspended   = "seat_suspended"
	KindSeatReactivated = "seat_reactivated"
	KindPolicyChanged   = "policy_changed"
	KindTrueupComputed  = "trueup_computed"
	KindTrueupApplied   = "trueup_applied"
)

// billing_events statuses.
const (
	StatusPending = "pending"
	StatusApplied = "applied"
	StatusSkipped = "skipped"
)

// Job kinds of this unit (all seeded in job_kinds).
const (
	JobSeatSnapshot     = "billing.seat_snapshot"
	JobProrationTrueup  = "billing.proration_trueup"
	JobSyncSeatQuantity = "billing.sync_seat_quantity"
)

// ErrSeatPayload marks a member event that cannot be read; it is permanent, a retry cannot fix it.
var ErrSeatPayload = errors.New("billing: unreadable seat event payload")

// SeatCounts is identity.count_seats: the seat holders by member type plus the informational suspended and excluded counts.
type SeatCounts struct{ Internal, Customer, Guest, Suspended, Excluded int }

// SeatSettings is the seat policy of a workspace (workspace_plans). Weights is only read by the weighted policy; nil means the defaults.
type SeatSettings struct {
	PlanKey, Policy string
	Weights         map[string]float64
}

// BillableSeats is the billable count of a workspace under its policy. Quantity is what is sent to the provider (ceil).
type BillableSeats struct {
	Counts   SeatCounts
	Policy   string
	Weights  map[string]float64
	Seats    Seats
	Quantity int
}

// SeatEvent is one consumed identity member event (RecordChange input). EventID is the outbox event id: replays of it never double count.
type SeatEvent struct {
	Workspace, EventID, UserID uuid.UUID
	MemberType, Cause          string
	OccurredAt                 time.Time
}

// LedgerRow is one billing_events row.
type LedgerRow struct {
	ID, Workspace, UserID, SourceEventID uuid.UUID
	Kind, MemberType, PlanKey, Status    string
	Key, Currency, ExternalRef           string
	OccurredAt                           time.Time
	Delta, After                         Seats
	UnitCents                            int64
	AmountCents                          *int64
	PeriodStart, PeriodEnd               time.Time
}

// LedgerHead is the newest ledger row of a workspace; the zero value means an empty ledger.
type LedgerHead struct {
	ID    uuid.UUID
	After Seats
}

// Snapshot is one seat_snapshots row.
type Snapshot struct {
	Workspace     uuid.UUID
	Day           time.Time
	Counts        SeatCounts
	Billable      Seats
	Peak          Seats
	Policy        string
	Weights       map[string]float64
	PolicyChanged bool
}

// SeatSubscription is the subscription mirror as the seat jobs need it. UnitPriceCents comes from the mirror (the provider price), never a constant.
type SeatSubscription struct {
	Ref, CustomerRef, Interval, Currency string
	Quantity                             int
	UnitPriceCents                       int64
	PeriodStart, PeriodEnd               time.Time
}

// SnapDay is one day of the true-up input: the end-of-day and the peak billable seats.
type SnapDay struct {
	Day       time.Time
	EOD, Peak Seats
}
