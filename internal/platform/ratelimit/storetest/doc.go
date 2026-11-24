// Package storetest is the conformance contract of ratelimit.Store: Run executes the same logical cases against any implementation, the
// reference in-memory Mem today and the Postgres adapter (draqen_system pool, U81 tables) when it exists.
//
// The adapter must pass every case on the real migrated schema, through the approved least-privilege role and tenant context. Cases that
// need a database (RLS, role isolation, concurrent upserts under lock, durable receipts after a process restart, int32/int64 limits of
// api_usage_hourly) are listed in Pending and are NOT covered by Mem; an adapter unit must add them before it is accepted. The atomic slice
// reservation of F19 8.4 is also pending: Store.Merge expresses only a read (zero cost) and a merge, not a reservation.
package storetest

// Pending lists what this suite does not prove and a real adapter must (owner decisions in brackets).
var Pending = []string{
	"RLS and role isolation: no context and a foreign WITH CHECK fail closed; no owner or BYPASSRLS fallback",
	"concurrent upserts of identical and different keys: no lost update, no deadlock, deterministic lock order",
	"receipts committed atomically with their effect and durable across a process restart, with a retention horizon [owner]",
	"api_usage_hourly integer limits, fractional cost policy [owner] and rejection of out-of-range input",
	"context cancellation before commit and while waiting for locks (known rollback versus unknown outcome)",
	"atomic slice reservation (lease) with bounded overshoot [owner decision, needs a Store interface change]",
	"global (workspace-less) subjects once U81 fixes the primary key to include the workspace (cross-PR to #33)",
}
