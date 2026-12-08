# Role contract of the api-profile limiter (F00-U114 redo, decision B46-7)

Statements: `db/migrations/platform/20260101000755_limiter_tenant_functions.sql`. Go side: `APIStore` (`api_store*.go`) and the transaction hook of the `Engine` (`flush_tx*.go`).
The api profile has no system pool, so the limiter state of ONE workspace is merged inside the request transaction of `draqen_app`.

| Need | Interface |
|---|---|
| Merge the leaky-bucket deltas of one batch of the context workspace | `ops.limiter_merge(batch uuid, items jsonb)`: SECURITY DEFINER, owner `draqen_definer`, `search_path = pg_catalog, pg_temp`, EXECUTE for `draqen_app` only |
| Add the api_usage_hourly rows of one batch of the context workspace | `ops.limiter_add_usage(batch uuid, rows jsonb)`: SECURITY INVOKER (the rights and the RLS of `draqen_app`), EXECUTE for `draqen_app` only |
| Bucket arithmetic and bucket row locks | unchanged: `ops.limiter_merge_bucket` and `ops.limiter_read_bucket` (system role only; `ops.limiter_merge` runs them as their owner, so `draqen_app` still has no privilege on `rate_limit_buckets` and no EXECUTE on the single-bucket functions) |
| Batch receipts | rows of `idempotency_keys` (credential_ref `system`, scope `ratelimit.merge` or `ratelimit.usage`, key = batch id, `expires_at` = 35 days); `draqen_definer` holds column grants SELECT and INSERT on that table, `ws_isolation` applies to it |

## What the functions guarantee
- **Context.** The workspace is the `app.workspace_id` setting of the transaction (a bug guard, not authentication: 01 3.0.1, like `ws_isolation`). No setting, or the nil uuid: 42501. Every item carries its workspace; ONE item of another workspace refuses the whole call (42501) before any write.
- **Same rows as PgStore.** The subject id is `w:<workspace>:<id>`, the encoding of `PgStore`, so both stores read and write one row per bucket. Global buckets (no workspace: IP, UI) are not reachable from the api profile.
- **Bounded work.** At most 64 items per call (54000 above); `MaxTxItems` in Go. One call is one batch of one workspace.
- **Receipt per batch.** A replay of a batch id answers the current levels and applies nothing. The same id with other content answers `mismatch` and applies nothing. A UUIDv7 id older than 34 days, or more than 1 day ahead, answers `stale` and is never applied: the receipt lives 35 days (the purge job `system.idempotency_purge` removes it after `expires_at`), so a replay is either answered from the receipt or refused, never counted twice. An id that is not a UUIDv7 raises 22023 (the Go side validates first).
- **Outcomes, not exceptions, for data.** `stale` and `mismatch` are return values: an exception inside a request transaction would abort it. The Go side additionally runs the call in a savepoint, so a limiter failure never fails the request.
- **Lock order.** Fixed order inside the call: items by (kind, id, dimension), usage rows by key. In the transaction the limiter comes after the domain steps 1 to 7 and before `ops.next_sync_id` (step 8). `lockorderlint` classifies a statement that names either function as the class `limiter` and reports it after the allocation (`after-sync`) or before a domain step (`lock-order`); nothing is hidden from the lint (`TxStore` is deliberately not a `Store`, so the timer path cannot reach these statements).
- **Mixed use.** `PgStore` locks a bucket by advisory lock and then the row; `ops.limiter_merge` locks rows only. Two transactions that share two or more buckets in opposite order, one from each store, can still deadlock; the victim gets 40P01 (the worker flush keeps its batch, the api flush rolls back to its savepoint and keeps its batch). Worker and api profiles do not normally write the same workspace buckets (residual, owner to confirm).

## Engine contract (`flush_tx*.go`)
- `Attach(ctx, tx)` is called as the first thing a read-write tenant transaction does, before the events unit exists, so the limiter hook runs before the unit's seal. It registers a before-commit hook (one batch of the transaction's workspace) and an on-commit hook (the acknowledgement).
- A batch is dropped from memory only by the on-commit hook, i.e. after the commit; a rollback keeps it and the next transaction of that workspace resends it with the SAME id (a lease of `RetryLease` stops concurrent transactions from sending it twice; a duplicate is harmless because of the receipt).
- Batches are per workspace, at most `MaxTxItems` deltas and rows; `MaxRetryBatches` bounds the retained batches (beyond it the oldest is dropped and counted in `Lost`).
- `FlushWorkspace(ctx, db, ws)` sends the pending state of a workspace in a short transaction of its own, for traffic that opens no write transaction (read-only requests). Whether the wiring calls it is a proposal awaiting owner.
