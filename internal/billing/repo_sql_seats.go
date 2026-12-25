package billing

// SQL of PgSeatStore: every statement calls one SECURITY DEFINER function of schema billing (migration 20261225010000). No table is touched directly.
const (
	sqlSeatLedgerBegin      = `SELECT r_existing, r_head_id, r_head_after FROM billing.seat_ledger_begin($1, $2)`
	sqlSeatLedgerAppend     = `SELECT billing.seat_ledger_append($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)`
	sqlSeatLedgerByKey      = `SELECT r_id, r_user, r_source, r_kind, r_member_type, r_plan_key, r_status, r_key, r_currency, r_external_ref, r_occurred_at, r_delta, r_after, r_unit_cents, r_amount_cents, r_period_start, r_period_end FROM billing.seat_ledger_by_key($1, $2)`
	sqlSeatLedgerHead       = `SELECT r_head_id, r_head_after FROM billing.seat_ledger_head($1)`
	sqlSeatTrueupSettle     = `SELECT billing.seat_trueup_settle($1, $2, $3, $4)`
	sqlSeatPeakBetween      = `SELECT billing.seat_peak_between($1, $2, $3)`
	sqlSeatSnapshotPut      = `SELECT billing.seat_snapshot_put($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::text::jsonb, $12)`
	sqlSeatSnapshotsBetween = `SELECT r_day, r_billable, r_peak FROM billing.seat_snapshots_between($1, $2, $3)`
)
