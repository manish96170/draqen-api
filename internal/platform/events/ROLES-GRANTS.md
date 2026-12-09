# Role contract of the relay and the consumers (U58 and the D3/D4 follow-up)

Checked by `CheckRoleContract` (every relay and dispatcher start) and by `roles_conform_test.go`
(`go test -tags 'dbtest rolesconform' -run Conform ./internal/platform/events/eventqueue`, no stand-in, no recorded violation).
The statements live in `db/migrations/platform/20260101000500_roles_and_grants.sql` and `20260101000520_limiter_relay_grants.sql`.

Owner decision D4 (binding): the system role marks relay state; `draqen_app` has no direct access to `outbox` (beyond INSERT, the emit path) or
`consumer_inbox` (data-model 01 4.5: "outbox: no tenant SELECT"); envelopes and inbox claims go through definer functions bound to `app.set_context`.

| Need | Interface |
|---|---|
| Relay loads and marks rows of every workspace | `draqen_system`: column SELECT of the metadata columns, UPDATE of `relayed_at, attempts, next_attempt_at` only, never `envelope`, `payload_ref`, `workspace_id` |
| Instance alert row (`workspace_id` NULL) | `draqen_system` INSERT, pinned by a permissive and a RESTRICTIVE policy to `workspace_id IS NULL AND type = 'system.outbox_lag_alert'` |
| Instance alert `system.partition_default_used` (`tick-partitions`) | `ops.raise_partition_default_used(text)`, EXECUTE for `draqen_system` only; `draqen_definer` holds INSERT on the outbox and its partitions and the policy `definer_partition_alert_insert` (no workspace, that type); the system role's own insert policies stay pinned to the lag alert |
| Consumer of an instance event reads its envelope | `ops.system_outbox_envelope(uuid, timestamptz)`, EXECUTE for `draqen_system` only |
| Consumer of a tenant event reads its envelope and topics | `ops.read_outbox_envelope(uuid, timestamptz)`, EXECUTE for `draqen_app` only; answers only for the row whose workspace is the workspace of the context (policy `definer_tenant_envelope` and the body), no context: 42501 |
| Consumer claims (consumer, event) once | `ops.claim_consumer_inbox(text, uuid)`, EXECUTE for `draqen_app` only; lock, 48 h idempotency check (the 2-day retention, U85) and insert for the context workspace; READ COMMITTED required (25000) |
| Instance consumers | `draqen_system` SELECT and INSERT on `consumer_inbox` rows with `workspace_id` NULL (restrictive nil-only policy) |
| Tenant jobs published by the relay | `draqen_app` INSERT on `jobs` under the workspace context, in a transaction of its own (`ModeDeduped`, at least once, NOT atomic with the mark); the mark follows as the system role. See "Delivery" below |

Functions: owner `draqen_definer`, `SET search_path = pg_catalog, pg_temp`, no EXECUTE for PUBLIC (see `RelayContract` in `relay_contract.go`).

Partitions of `outbox` and `consumer_inbox` carry the grants of their parent (U29 M08). The contract asserts the property that makes that safe instead of
refusing the grants: every partition has ENABLE and FORCE ROW LEVEL SECURITY and no policy of its own, so a direct access reaches no row.

## Delivery of tenant events (F00 8.9 wording)
The Postgres publisher declares `ModeDeduped`, not `ModeAtomic`: the jobs of a workspace are committed by `draqen_app` before the system role marks the rows, so
a failure between the two republishes them. The dedupe key (outbox id and queue) makes that a no-op while the job is queued; once it has run, the consumer
inbox (48 h) makes the redelivery a no-op. Lock liveness: immediately before the tenant transaction commits, the relay re-checks on the system transaction
(`pg_try_advisory_xact_lock` of the same key, a `/* relay-fence */` statement) that it is alive and still holds the scope's lock; a lost system connection aborts
the tenant transaction. The residual window is a failure between that check and the commit: the jobs are then published without the lock; the next relay
restarts from the oldest unrelayed position, so order is restored by the position order of the queue and the dedupe key, not by atomicity.

## Limits and rules
- **Context is not authentication.** `ops.read_outbox_envelope` and `ops.claim_consumer_inbox` use the `app.workspace_id` setting, a bug guard of data-model 01
  3.0.1 that a session can set itself, exactly like the `ws_isolation` policy of every tenant table. They never return or write a row of another workspace than
  the setting says (`TestForgedContextIsNoStrongerThanWsIsolation`). Proposal awaiting owner: authenticated tenant binding (for example a signed per-connection
  context) is deferred.
- **Partitions.** Migrations 500 and 520 grant the bootstrap partitions by name (migrationlint refuses DO blocks and bulk grants). On a database whose retention
  already dropped one of them, 520 fails closed with 42P01 and applies nothing (`TestMigration520FailsClosedWhenABootstrapPartitionWasDropped`). Recreate the
  empty partition first and restore BOTH halves of its protection: (1) `ENABLE` and `FORCE ROW LEVEL SECURITY` and no policy of its own, and (2) the grants of its
  parent, exactly. A recreated child without RLS exposes its rows to every role that holds a grant on it; `CheckRoleContract` refuses it ("a partition of outbox
  lacks FORCE ROW LEVEL SECURITY or has a policy of its own") and the test reads the row directly before and after the repair. The partition-creation job (U67)
  must do both for every new partition, and the U59 lint should assert it; `TestNewPartitionWithoutGrantsIsListed` shows the grant gap.
- **Restrictive policies.** The PUBLIC `ws_isolation` policy is keyed on a setting any session can set, so the system role's nil-only limits are RESTRICTIVE
  policies (`system_nil_only` on consumer_inbox, `system_insert_nil_only` on outbox). The contract requires them to exist and be pinned, and refuses any
  PUBLIC or `draqen_definer` policy of those tables that is not `ws_isolation`. The outbox pin must be a restrictive policy exactly FOR INSERT: no other
  restrictive policy (SELECT, UPDATE, DELETE or ALL) may apply to the system role on outbox, because it would hide tenant rows from the relay and the lag query and
  the relay would report an empty queue (a silent stall). consumer_inbox keeps its pinned FOR ALL nil-only restrictive policy: the system role only touches instance rows there.
- **Queue.** `NewTxPublisher` accepts exactly `*queue.PG` (a type switch on the dynamic type: a wrapper that embeds it and overrides `Publish` is refused with
  `ErrQueueNotTransactional`, as are a plain queue and nil). Any other queue uses `NewFencedPublisher`.
- **Omitted policy expressions.** PostgreSQL treats an omitted USING or WITH CHECK as TRUE. The contract therefore never reads NULL as a pin: SELECT, UPDATE and
  DELETE need a pinned USING, INSERT a pinned WITH CHECK, and a FOR ALL or UPDATE policy without WITH CHECK is checked by its USING, which must then be the pin.
- **Reviewed bodies.** `CheckRoleContract` pins owner, `search_path`, the exact EXECUTE set, an md5 of the whitespace-normalized body and the deparsed policy
  expression of `definer_tenant_envelope`. Changing a body on purpose means updating the constant in `relay_contract.go` in the same commit.

## Ordered SQS relay (U107, B46-1): `ModeFencedPG`
No new role, grant or migration: the position fence reuses `outbox_relay_state` (the system role already has SELECT, INSERT and UPDATE, checked by `RelayContract`).
- **Fence row.** One row per scope named `fence:<workspace id>` (`fence:instance` for workspace NULL). `leader_id` is the holder's claim token, `lease_until` bounds a dead holder
  (`RelayConfig.FenceLease`, 30 s), `last_relayed_ref` is `{v, epoch, queues: {queue: {sync_id, seq, micros, event_id}}}` (the epoch rises with every claim, a queue entry is the
  highest position and event id the transport acknowledged and never decreases). The relay's own row (`outbox`: pause flag, lag) is untouched.
- **Claim transaction (system).** Lock the fence row, refuse when another holder's lease is live, load the unrelayed rows in position order, write token, lease and epoch + 1.
- **Send.** Outside any transaction (a network send must not join one). `AckPublisher.PublishAcked` returns an acknowledgment per message; the dedupe id is the workspace id and
  `<outbox id>:<queue>`, stable across resends.
- **Acknowledge transaction (system).** Lock the fence row again; token or epoch changed: `ErrFenced`, nothing is marked and the fence is not moved (a stale or delayed relay). Else
  mark only the acknowledged prefix of the rows, merge the positions, release the lease and record the failed attempt of the first unacknowledged row. The relay never advances past
  position N before N is acknowledged; an unknown outcome is simply unacknowledged and resent.
- **Modes exclude each other per scope.** The fenced claim also takes the scope's advisory lock (the one `ModeDeduped` and `ModeAtomic` relays hold while they send and
  mark) inside the claim transaction, and a relay of any other mode checks, after taking that lock, that the fence lease of the scope is not live (`fenceLive`) and then skips the
  scope. So a relay of another mode that started first keeps the fenced relay out, and one that starts after the claim committed sees the lease and sends and marks nothing. A lease
  that ran out (a crashed holder) no longer blocks the other mode. A stale holder fails closed: its settle takes the scope lock first (not got: `ErrFenced`), compares token and
  epoch, and treats an already marked row as `ErrFenced` too (nothing changes, at most a duplicate send that the dedupe id or the inbox absorbs). A relay of another mode counts rows
  that a stale settle marked between its load and its mark as relayed.
- **Consumer.** The inbox (`ops.claim_consumer_inbox`) dedupes by (consumer, event id) and never looks at a position. The position in the reference (`pos`, with the
  predecessor the relay sent before) is a hint: it only decides whether to ask for a catch-up.
- **Catch-up state (durable, stateless process).** One row of `outbox_relay_state` per stream, named `catchup:<queue>:<workspace|instance>` (a stream is the rows that route to
  the queue, whatever their ordering key; no migration, system role only, `draqen_app` has no privilege on the table). `last_relayed_ref` holds `tip` (every outbox row of the
  stream at or below it is handled, proved by a read of Postgres, never by a hint), `cursor` (where the pass under way resumes), `blocked` (this pass found an unrelayed row above
  the tip), `gap_since`, `next_at` and `backoff` (back-off and expiry), `token` and `until` (the lease) and `rerun`. The process keeps nothing: no per-stream memory, no
  eviction, no capacity, so a restart, a cold instance or any number of other streams change nothing.
- **Hint.** After a delivery was handled (and only when `OnCatchUp` is set) the dispatcher reads the stream's state (one primary-key read, bounded by a timeout, an error is a missed
  hint). A position at or below the tip, or one whose predecessor is the tip, raises nothing; anything else raises a `gap` signal (`consumer_catchup_needed_total`) unless the
  back-off runs. A stream seen for the first time starts at the zero tip and its first pass reads from the start of the retained outbox rows of the
  stream. It never skips a row: a relayed row that is older than the inbox window (48 h) and was never handled is handled; one that was handled long ago is handled again
  (the inbox no longer remembers it), which the handler idempotency contract must tolerate; the replay is counted (`consumer_catchup_bootstrap_replayed_total`).
- **`Dispatcher.CatchUp`.** (1) Take the lease: a call inside the back-off, or one that finds a live lease, returns; the latter raises the request counter `req` (and marks the stream `due`). (2) Read the outbox rows above the
  cursor in pages of 1000, filtered in SQL (workspace or instance, `topics && <topics of the queue>`) before the limit, bounded by position only (`created_at` says nothing about
  a row's neighbours); feed every relayed row through `Deliver` (a handled event is a no-op) and move the tip over the rows handled before the first unrelayed one; save tip and
  cursor after every page. (3) At the end of the stream the pass is clean (back-off cleared) or blocked by an unrelayed row: then the cursor goes back to the tip, so rows relayed
  meanwhile below the cursor are seen by the next pass, and the back-off is raised (2 s, doubling to 60 s, no retry budget). A pass that resumes a pass an earlier call left behind
  rereads from the tip before it judges. (4) The read under way started after the requests up to `obs`; if `req > obs` when it ends, a request arrived after the read started, so the holder
  reads once more (at most twice) and the new read observes every request so far. A request still unserved after the allowed rereads stays pending (`due`): it is never
  cleared unserved. An unfinished pass (20 s) keeps its cursor and sets no back-off. A failed pass keeps what it did and raises the
  back-off. A blocker older than one hour (from the first pass it blocked) is given up (the approved expiry, B46-1): the tip moves over it,
  `consumer_catchup_unresolved_total` counts it, and the abandoned positions (at most 100 per expiry, 200 per stream, `consumer_catchup_abandoned_rows_total` and
  `..._overflow_total`) are recorded with their time in `gaps` of the state row: the durable evidence. The stream stays `due` at a slow pace (a minute) and the first thing every lease-taking
  pass does (before the main scan, so a later row whose handler keeps failing, or a scan that never completes, cannot hold it back) is one query for exactly those positions:
  a row relayed since is handled (`consumer_catchup_recovered_total`) and a failing handler keeps its position. A position is forgotten only because that query checked it in
  the same pass: it is gone, or still unrelayed after 24 h (`consumer_catchup_abandoned_forgotten_total`); a failed query forgets nothing and time alone never does. A pass
  that sees unrelayed rows remembers the first 100 of them (`pend`, `pend_more` counts the rest) and rereads them by position at the start of every later call of the same pass
  and at its end. A row relayed since is handled. When the LAST blocker is settled the tip does NOT move to the cursor: the rows below the cursor were read before the blockers
  were handled, and a row may have committed below it since (workspace sync-id allocation serialises commits, the instance stream is not proven). The cursor goes back to the
  tip: at the start of a call the same scan goes on from the tip; at the end of a pass the pass returns "tip rescan required" (`outUnfinished`: still due, no back-off), and
  the next call or `CatchUpDue` rescans. **Every pass that ends behind unrelayed rows ends at the tip** (cursor = tip, nothing pending): the next pass starts again at the tip
  and reads and delivers the rows behind the blockers again; the inbox makes that harmless (one effect), the cost is one duplicate delivery of every row between the tip and the
  end of the stream per blocked pass, bounded by the back-off (2 s to 60 s). A pass always reads at least one page, so every call moves the cursor forward whatever the budget; a
  pass that ends behind unrelayed rows starts the one hour clock, and the expiry records the first 100 of them as abandoned positions and counts the rest
  (`consumer_catchup_abandoned_overflow_total`): rows beyond that bound are the documented loss. **Budget of the rechecks:** ONE parent scope per pass, a quarter of what is left
  of the call (at most a quarter of a call), shared by the abandoned positions and the pending rows (at the start of the pass and at its end: the end uses what is left of the
  parent, there is no second scope): the abandoned positions get half of it and five Deliver attempts (the gap scope is cancelled before the pending rows start), the pending rows the
  other half and five, each starting where the previous pass stopped (`gap_off`, `pend_off`). When a quarter of the call is below 5 ms the pass **probes** instead: one bounded
  query (at most 1 ms and a quarter of what is left) and at most one Deliver, on one family only, the abandoned positions and the pending rows in turn (`probe_gap`, advanced after
  a probe query that ran), so a stream called only with tiny deadlines still serves both. Three quarters of the call always remain for the main scan, which always reads a page and
  whose progress does not depend on the rechecks. A relayed row whose handler fails in the main scan is treated like an unrelayed one (poison, `consumer_catchup_poison_total`): it blocks
  the tip at itself, it is remembered with the pending rows, the scan goes on so the healthy rows behind it are handled, the pass fails at its end (back-off) and ends blocked, so
  the hour clock runs; after the hour it is recorded as an abandoned position (retried every minute until its handler works) and the tip passes it. Five handler failures in
  a row end the pass instead (a handler or database that is down, not bad rows); every pass that ends because of handler failures starts the hour clock if it is not running. A permanent
  `Deliver` failure does not hold the tip (`consumer_catchup_permanent_total`).
- **`Dispatcher.CatchUpDue(ctx, limit)`.** A hint is raised only by a delivery, so when deliveries stop pending work needs a trigger of its own: `CatchUpDue` selects the streams
  whose durable state is `due` (a failed, unfinished or blocked pass, an unserved request, a first sight nobody ran, a pass under way) whose back-off is over and whose lease is
  free or expired, and runs them under the same lease rules (safe from several processes), the stream that has waited longest first (`last`, stamped by every pass), so a stream that
  stays due without a back-off cannot starve a retry. It is meant to be called periodically (every ten seconds or so) by the worker or a
  scheduler. It does not find a stream with no pending state: a delivery that was lost with nothing after it is still invisible (OPEN). The checked-in worker wires neither
  `OnCatchUp` nor `CatchUpDue` yet (follow-up).
- **Bounds.** Every database call and every handler call has its own 10 s timeout, a call lasts 40 s at most, and the lease (60 s, consumer clock) runs out by itself: a holder
  that crashed or hangs frees the stream, and when it wakes its writes are refused (compare-and-set on the lease token, `ErrLeaseLost`). The call itself returns by its deadline even when a handler ignores
  its context: the pass runs in a goroutine, a pass given up (after a 500 ms grace) is released with the back-off started and `consumer_catchup_abandoned_total` counted, its
  lease token is gone so every later write is refused, and it stops before its next `Deliver`; the hung `Deliver` itself may complete later, a duplicate the inbox absorbs. A
  panic or a cancel releases the lease and starts the back-off. **Bulkhead (per pool):** a `CatchUpLimiter` bounds the passes that run at once against one database pool, across every dispatcher it is
  given to. Dispatchers do NOT find each other: the composition root builds ONE limiter per pool (`NewCatchUpLimiter`) and injects it as `DispatcherConfig.Limiter` into
  every dispatcher on that pool. A dispatcher without an injected limiter has a private one (`MaxCatchUps`, default 2) that bounds only that dispatcher. Abandoned passes keep their slot until the handler has really returned; a pass that finds no slot is
  released with its back-off at once and returns `ErrCatchUpBusy` (`consumer_catchup_rejected_total`), it never waits for a pool connection. A call and its goroutine decide
  by one compare-and-swap who accounts for an abandoned pass, so nothing stays counted as an orphan. A handler that ignores its context for ten minutes cannot be killed
  by Go: its slot is reported as leaked (`Dispatcher.CatchUpHealth().Leaked`, `consumer_catchup_orphans_leaked_total`, once per orphan) as the health signal to alert on and restart the process. Keep the limit well below the database pool size: a hung handler holds one connection. A caller that cannot get the lease does not read and does not disturb the holder. The read of one page costs the workspace's retained outbox rows
  (an index on `workspace_id` per partition; `TestCatchUpReadUsesTheWorkspaceIndex`).
- **Contract check.** `CheckRoleContract` also refuses to start when `draqen_app` holds any privilege on `outbox_relay_state` (the fence rows).
- **Not claimed.** Strict order across a lease loss: a delayed send of the previous holder can arrive behind newer events (a consumer needing strict order catches up from Postgres).
