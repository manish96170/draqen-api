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
  predecessor the relay sent before) is a hint. Per (queue, workspace, group) the consumer's watch keeps: the **tip** (the highest position such that every outbox row of the stream
  at or below it is known handled), the handled positions above it (at most 1000) and the highest position delivered. The stream is open while handled positions wait above the tip.
  The prev link only raises a catch-up early (and moves the tip over the one event that directly follows it); the tip passes more than that only on what Postgres says.
- **Catch-up.** A signal (`gap`, or `reorder` for a late arrival, counted by `consumer_catchup_needed_total`) makes `Dispatcher.CatchUp` read the stream's outbox rows in
  (tip, highest delivered] as the system role (metadata columns only), the unrelayed ones too. Relayed rows are fed through `Deliver` (the inbox makes a handled event a no-op); an
  unrelayed row exists but has not arrived (in flight or waiting for a resend), so it keeps the tip below it. The tip then moves to the last row such that all rows up to it are
  handled. The lower bound of every catch-up is the tip, never above the smallest unhandled row. A catch-up cannot restore strict handler order (it runs after the newer event was
  handled); it guarantees that nothing is missed.
- **Scan cursor.** The read filters in SQL, before its page limit, on the workspace (or instance), the topics that route to the queue (`topics && ...`) and the group, so rows of
  other queues are never read. A call reads at most 5000 stream rows; the watch keeps a scan cursor independent of the tip: an unfinished pass resumes at the cursor (the unrelayed
  rows it found are remembered as blockers), a finished pass starts again at the tip so rows marked since are seen, and a delivery that lands below the cursor restarts the pass.
  An unfinished pass continues on the next delivery without back-off. The tip still moves only over verified contiguity (just below the lowest blocker). The read is bounded by workspace and
  position range only: `created_at` is not near the neighbouring positions of a row (a time-keyed event carries its occurrence time, a long transaction or a skewed clock the same),
  so no creation window may decide which positions the tip can pass. PostgreSQL reads the workspace through an index that starts with `workspace_id` in every partition; there is no
  index on the sync id range (OPEN: migrationlint refuses the only online way to build one on a partitioned table). The cost of one page is the workspace's retained outbox rows,
  paid only while a gap is open and rate limited by the back-off (`TestCatchUpReadUsesTheWorkspaceIndex`).
- **Retries.** No signal budget: while the stream sees deliveries and a gap persists, the catch-up repeats with back-off 2 s doubling to 60 s (a late arrival repeats it at once).
  A gap older than one hour, or more than 1000 positions waiting behind it, is given up (the oldest first) and counted by `consumer_catchup_unresolved_total`. There is no
  timer (a silent stream is not retried), events newer than the highest delivered position are invisible to the watch, and a restart loses it (the first event seen becomes the tip).
- **Contract check.** `CheckRoleContract` also refuses to start when `draqen_app` holds any privilege on `outbox_relay_state` (the fence rows).
- **Not claimed.** Strict order across a lease loss: a delayed send of the previous holder can arrive behind newer events (a consumer needing strict order catches up from Postgres).
