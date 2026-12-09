# Catalogue: domain events and outbox (v0.1)

Status: draft for review. Binding for every domain file (`data-model/00-conventions.md` section 4: event types are `<entity>.<verb>` in the past tense). Sources: ADR-004 (queue), ADR-010 (API), ADR-011 (serverless), `12-api-conventions.md` sections 9-10, `09-automation-rules-and-loops.md`, `14-discovery-questions.md`, every `ui/*.md`, `02-feature-catalog.md`.
Sibling catalogues: `catalogs/permissions.md` (atoms). Event names here are the ones domain files cite in "events emitted".

How to read this file: section 1 is the architecture and guarantees, section 2 the envelope (JSON Schema), section 3 the catalogue (one table per entity), section 4 the mapping tables consumers are generated from, section 5 queues and topics, section 6 timers, section 7 customer-visibility filtering, section 8 UI-action traceability, section 9 decisions needed. Where a table cell must hold a list it uses commas; `?` after a type means nullable/optional; `x[]` means array.

---

## 1. Architecture recap

### 1.1 One transaction, three writes
Every mutation (API handler, rule action, importer chunk, timer job) runs in **one Postgres transaction** that does, in this order:
1. `SET LOCAL app.workspace_id` (RLS), authorisation, gates (gates run **inside** the transaction and are not events; a gate failure rolls back and returns `422 gate_failed`).
2. The business change (rows, `version` bump).
3. **Allocate `sync_id`** (section 1.4), one per transaction.
4. Insert the **history row** where the entity has one: `issue_events` (issue-scoped, powers the History tab and analytics), `audit_log` (admin/security events, hash chain, section 1.7), or the entity's own log table (`rule_runs`, `webhook_deliveries`, `email_messages`, `notifications`).
5. Insert one **`outbox` row per event** (the full envelope, section 2) and one **`change_log` row per changed entity** (compact invalidation record used by realtime and `GET /v1/sync`).
`COMMIT`. Nothing outside the database is touched inside the transaction. If the transaction rolls back, no event exists. If it commits, the event is guaranteed to be relayed (outbox pattern, ADR-004).

Granularity rule: **fine-grained events** (`issue.status_changed`, `issue.assignee_added`, ...) are written to `issue_events` and the outbox and feed notifications, rules, SLA and analytics. One **rollup event per entity per transaction** (`issue.updated`, `project.updated`, ...) carries the full snapshot, `changed[]` and `updated_from`; it feeds webhooks, realtime, sync connectors and search/embedding indexers. A webhook subscriber therefore gets exactly one `Issue/update` per mutation, never one per field (Linear behaviour).

### 1.2 Relay
```
API tx commit --kick--> relay (in-process, best effort)
scheduler `tick-outbox` (every 1 min) --> relay sweeper (rows unrelayed > 5 s)
relay: SELECT ... FROM outbox WHERE relayed_at IS NULL ORDER BY workspace_id, sync_id, seq
       FOR UPDATE SKIP LOCKED LIMIT 100
       for each row: topics = route(type)  (static table generated from section 4)
       publish one message per topic via Queue.Publish(topic, envelope_ref)   -- adapter
       UPDATE outbox SET relayed_at = now()
```
| Mode | `Queue` adapter | Notes |
|---|---|---|
| Container / on-prem | Postgres `jobs` table (`queue`, `payload`, `run_at`, `group_key`), `cmd/worker` polls with `SKIP LOCKED`, 200 ms idle back-off | zero extra services |
| AWS serverless | SQS (standard; FIFO only for `dq-events-audit-siem.fifo`) -> Lambda `worker-events` (batch 10, partial-batch failure, DLQ after 5 receives) | `scheduler` Lambda runs the sweeper |
| GCP serverless | Cloud Tasks (or Pub/Sub) -> Cloud Run | no native ordering: consumers use version guards |
The relay publishes the **envelope reference** (`outbox.id`, `type`, `workspace_id`, `ordering_key`) when the envelope is above 200 KB or the queue has a smaller limit; consumers load the row. Envelopes above 200 KB never occur on the hot path: rich-text bodies travel as `{text}` truncated to 16 KB (`text_truncated=true`), bigger payloads spill to S3 (`payload_ref`).
Publishing is **at-least-once**: if the relay crashes after publishing and before `relayed_at`, the row is published again. Every consumer is idempotent (section 1.5).
**External transport fence (as built, batch 6, F00-U13):** a transaction lock cannot stop a network send that is already in flight, so a stale relay can resend an older event after a newer one. The Postgres adapter is atomic with the mark (the `event.dispatch` job rows are written in the relay's own transaction). Any other transport (SQS, Cloud Tasks) must fence per (workspace, destination queue) on the position `(sync_id, seq, created_at)`, accept only a greater position (equal only for the same dedupe key) and drop a stale resend; the relay refuses a publisher that declares neither atomic nor fenced mode.
Outbox rows are deleted by the `retention` timer 7 days after `relayed_at` (daily partitions, drop partition). DLQ messages raise `system.dlq_message_received`.

### 1.3 Consumers
| Consumer | Queue / source | What it does | Reads |
|---|---|---|---|
| `webhooks` | `dq-events-webhooks` | Matches subscriptions (resource type, team, `include_internal`), builds the projected body, signs, POSTs, retries 1 min / 1 h / 6 h, writes `webhook_deliveries` | events with a webhook mapping (section 4.1) |
| `notifications` | `dq-events-notifications` | Computes recipients, applies prefs/locks/snooze/quiet hours, writes `notifications`, enqueues channel sends | events with a notification mapping (4.2) |
| channel dispatchers | `dq-notify-email`, `dq-notify-slack`, `dq-notify-teams`, `dq-notify-push` | Send per channel with provider rate limits, write `notification.dispatched` | `notification.created` |
| `rules` | `dq-events-rules` | Evaluates triggers, conditions, actions; writes `rule_runs`; loop guard (1.6) | events with a rule trigger (4.3) |
| `sla` | `dq-events-sla` | Recomputes `issue_sla` from current state: start, pause, resume, due date, met | issue/comment/status/priority/customer events |
| `realtime` | `change_log` (not a queue) | SSE invalidations, `GET /v1/events/poll`, `GET /v1/sync` | `change_log` ordered by `sync_id` |
| `analytics` | `dq-events-analytics` | Appends to the analytics sink (Postgres rollups now, ClickHouse/DuckDB later), recomputes rollups | issue-scoped events plus `AN`-marked events |
| `sync-out` | `dq-events-sync` | Pushes changes to Linear/Jira connectors | rollup events of entities with `external_refs` or in a connector scope |
| `index` | `dq-events-index` | Upserts `tsvector`, trigram and `embeddings`; attachment text; debounced 2 s per entity | rollup events and `file.text_extracted` |
| `rollups` | `dq-events-rollups` | Recomputes progress for parent issue, milestone, project, cycle; `cycle_snapshots`; `daily_issue_stats` | `issue.completed`, `issue.parent_changed`, `issue.cycle_changed`, ... |
| `view-matcher` | `dq-events-views` | Detects "new item matches subscribed view" and batches `view.new_match` | `issue.created`, `issue.updated`, `project.updated` |
| `public-site` | `dq-events-publish` | Pre-renders KB/release-note/roadmap-share pages to S3, invalidates CloudFront | KB, release, share-link events |
| `cache-invalidator` | `dq-events-config` | Drops in-memory caches (authz, effective field config, entitlements) via SSE `sys` channel and instance polling | `authz.invalidated`, `config_version.published`, `setting.updated`, `entitlement.changed` |
| `visibility` | `dq-jobs-bulk` | Recomputes customer-visibility flags when hide label, customer filter or mode changes | `customer.visibility_changed` |
| `siem` | `dq-events-audit-siem.fifo` | Streams audit rows to S3/webhook/Splunk/Syslog sinks (Enterprise) | audit rows |
| `audit` | **in the transaction** (not a queue) | Appends `audit_log` with hash chain (D-evt-7) | events marked `AU` |

### 1.4 `sync_id` allocation and `last_sync_id`
- Table `workspace_sync(workspace_id pk, last_sync_id bigint)`. A mutation runs `UPDATE workspace_sync SET last_sync_id = last_sync_id + 1 WHERE workspace_id = $1 RETURNING last_sync_id` **inside** its transaction. The row lock is held until commit, so `sync_id` order equals commit order and a reader that has seen `sync_id = N` has seen every committed change `<= N` (no gaps visible out of order; rolled-back transactions leave no gap because the increment rolls back too).
- All events of one transaction share the `sync_id` and are ordered by `seq` (0, 1, 2 ...). The mutation response returns `last_sync_id` (12-api section 6).
- Bulk paths (importer private path, batch update of 250) allocate **one `sync_id` per chunk** (`last_sync_id + 1`) so a 10k-issue import is not 10k row-lock round trips; `change_log` rows of the chunk share it.
- **Decision (Nov 19, spike S8 R2 and H11; D-evt-2 resolved): keep the per-workspace counter row; a database sequence is NOT adopted.** Measured at 200 tx/s on ONE workspace (a load about 100x the sizing assumption below): counter row tx p50/p95/p99 = 2.6/18/263 ms (199 tx/s, 0 errors), sequence 2.3/5.6/14 ms. The p99 comes from commit stalls while the row lock is held (the lock lives until commit); a sequence is faster but its values are not commit-ordered: a slow transaction can commit after a reader advanced past its id, so a delta read would silently miss a change. Commit order is the correctness property of the sync engine (ADR-012), so the counter row stays and the cost is bounded by these rules:
  1. **Allocate last.** `next_sync_id()` is the last statement before the history, `outbox` and `change_log` inserts (the emission order of 1.1), after authz, gates and the business change, so denied or invalid requests never touch the row and the lock window is the shortest possible.
  2. **One id per chunk, never per row.** Bulk paths (importer, batch update of 250, fan-out chunks, `MoveBatch`) reserve one id per chunk (`next_sync_id(ws, 1)`); `change_log` rows of the chunk share it.
  3. **No advisory locks and no second serialisation point.** The `UPDATE ... RETURNING` is the only lock (no `pg_advisory_xact_lock` around allocation); no network call, queue send or `sleep` happens between allocation and commit (the transaction ends with the three inserts and `COMMIT`).
  4. **Observe.** Metric `SyncAllocMs` (time of the allocation statement) and `SyncAllocWaitMs`; alarm when p99 > 100 ms for 15 minutes or a single workspace sustains more than 100 allocations/s.
  5. **Escape hatch (not implemented now).** Above that threshold switch that workspace to option (b) of D-evt-2 behind the same `last_sync_id` contract: a sequence plus a **visibility horizon** (readers only serve ids below the oldest in-flight transaction, from `pg_snapshot_xmin(pg_current_snapshot())` captured with each read), which costs about one extra snapshot read per delta and defers the newest changes by the longest open write transaction. Per-team counters were rejected (one client cursor per workspace needs a single order).
  Trade-offs accepted: writers of one workspace serialise on commit (p99 about 260 ms at 200 tx/s versus 14 ms with a sequence); in exchange no reader can miss a committed change and rolled-back transactions leave no gap.
- Load check: serialising writers per workspace is fine for the sizing assumptions (500 issues/week, ~50 concurrent users; even 50 writes/s on one workspace is a single-row update of well under 1 ms; the 200 tx/s measurement is a stress case). See D-evt-2 for the alternative.
- `change_log(workspace_id, sync_id, seq, entity_type, entity_id, action, scope jsonb, audience jsonb, created_at)`: one row per (entity, transaction), `action` in `create`, `update`, `remove`. Retained 30 days (D-evt-9); a client whose `since` is older gets `410 sync_expired` and must do a full refetch. `GET /v1/events/poll?since=` and `GET /v1/sync?since=` read this table; SSE tails it.

### 1.5 Guarantees and idempotency per consumer
Global: delivery is **at-least-once**; ordering is **per ordering key, best effort on standard queues**, made safe by version guards; nothing relies on exactly-once. Event `id` (UUIDv7) is unique; each event also has an `idempotency_key` (producer side, unique per workspace in `outbox`) so a retried producer (inbound email redelivery, git provider redelivery, `Webhook-Id`, importer chunk retry, timer fired twice) cannot create two events.
| Consumer | Idempotency | Ordering need | How it copes |
|---|---|---|---|
| webhooks | `Draqen-Delivery = uuidv5(webhook_id, event_id)`, so retries and redeliveries reuse the id; unique `(webhook_id, event_id)` in `webhook_deliveries` | none strict; per entity best effort | Body has `webhook_timestamp` and `data.updated_at`/`version`; receivers dedupe by delivery id and ignore older versions. Several events of one transaction for one entity are coalesced into one delivery |
| notifications | unique `(user_id, type, source_event_id)` | per user only for retraction (`comment.deleted` retracts unread `reply`/`mention`) | Retraction events are matched by `source_event_id`, so arrival order does not matter |
| channel dispatchers | unique `(notification_id, channel)`; provider idempotency token where offered (Slack `client_msg_id`, SES `MessageDeduplication` not available so a send log row is claimed first) | none | claim-then-send; a crash between send and log can duplicate one email (accepted) |
| rules | unique `(rule_id, trigger_event_id)` in `rule_runs`; action side effects carry `Idempotency-Key = run_id:step_index` | **per issue serial** (group key = issue id; FIFO in Postgres mode, advisory lock `hash(issue_id)` in Lambda mode) | Rules re-read **current** state under the lock, never trust the event snapshot for conditions; `trigger.updated_from` is taken from the event |
| sla | state-based recompute guarded by `issue_sla.version` | none | Recomputes from current issue state and event history; running twice yields the same result |
| realtime | client dedupes by `sync_id` (monotonic); `Last-Event-ID` resumes | total per workspace | `change_log` is the ordered source; invalidations are refetch hints, not data |
| analytics | unique event `id` in the sink | none | Rows carry `occurred_at` and `sync_id`; rollups are recomputed from sink contents |
| sync-out | `(connector_id, entity_id, entity_version)` op key plus `external_refs` | **per entity**: guard `last_synced_version`, drop if older | Standard queue plus guard; FIFO per entity optional (D-evt-6). Never re-exports events whose `origin` is this connector |
| index | upsert by `(entity_id)` with `version`; skip if `version <= indexed_version` | none | debounced 2 s |
| rollups | recompute from state, keyed by scope (project, cycle, parent) | none | coalesced per scope key |
| siem | audit row id | per workspace by audit `seq` | FIFO group = workspace_id |
| public-site | `(article_id, version)` | none | renders latest published version |

### 1.6 Loop guard (envelope fields `chain_id`, `depth`, `origin`, `chain_rules`)
- A **root event** is one caused by a human, an API key, an inbound edge (email, git, chat, incoming webhook), the importer or a timer. Its `chain_id` is a fresh UUIDv7, `depth = 0`, `chain_rules = []`.
- Anything a machine does **because of** an event (rule action, cascade, loop agent, sync write-back, git status mapping, macro) inherits the trigger's `chain_id`, sets `depth = trigger.depth + 1`, and appends `rule_id` to `chain_rules`; `origin.type` records the machine (`rule`, `loop`, `sync`, `git`, `chat`, `macro`).
- The rules consumer **skips** (and records `rule_run.skipped` with a reason) when: `depth >= max_depth` (default 5, per workspace setting, instance cap 10); the rule is already in `chain_rules` (same-rule re-entry); the event `origin` is the same rule or a restricted origin; or a cascade would revisit the same entity with the same changed field set within the chain.
- Rules never trigger on `rule_run.*`, `notification.*`, `webhook_delivery.*`, `email_message.*` (bookkeeping events have `RL: —`). Webhook delivery is never itself webhooked.
- Sync connectors drop events whose `origin = {type: sync, ref_id: connector_id}` (no echo), and for two-way field sets apply field ownership before write-back.
- Undo (`Mod+Z`) emits normal inverse events with `origin.type = undo`, new chain, plus `issue.undo_applied`.
- Imports: events carry `suppress` (envelope field) so the importer's private path can mute `notifications`, `rules`, `webhooks`, `sla` for the job (defaults in D-evt-5).

### 1.7 Audit
Events marked **AU** also write an `audit_log` row in the same transaction (admin and config changes with before/after, security events, sensitive access: view-as, export, internal webhook opt-in, elevation). The row stores `prev_hash` and `hash` (hash chain per workspace). `audit_log` is separate from `issue_events`. Retention per plan (admin-data section 4).

### 1.8 Ephemeral channels (no event, no outbox)
Presence heartbeat (`POST /v1/presence`, 30 s expiry), typing indicators, collaborative editing updates (`doc_updates`, WebSocket fan-out), `import_job.progress` ticks (SSE `job` channel only), in-modal draft autosave (`issue_drafts`, private), recents, read receipts of notification previews. These touch no `sync_id`.

---

## 2. Envelope (JSON Schema, draft 2020-12)

One schema for all events; `payload` and `updated_from` are specialised per `type` in section 3 (machine-readable per-type schemas are generated to `contract/events/<type>.schema.json` and must match section 3).

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "https://draqen.dev/schemas/event-envelope-v1.json",
  "title": "DraqenEvent",
  "type": "object",
  "additionalProperties": false,
  "required": ["schema_version", "id", "type", "workspace_id", "entity", "actor", "occurred_at",
               "sync_id", "seq", "chain_id", "depth", "origin", "visibility", "payload", "idempotency_key"],
  "properties": {
    "schema_version": { "const": 1 },
    "id": { "type": "string", "format": "uuid", "description": "UUIDv7, unique per event" },
    "type": { "type": "string", "pattern": "^[a-z_]+\\.[a-z_]+$", "description": "<entity>.<verb>, past tense" },
    "workspace_id": { "type": ["string", "null"], "format": "uuid", "description": "null only for instance_* events" },
    "entity": {
      "type": "object", "additionalProperties": false, "required": ["type", "id"],
      "properties": {
        "type": { "type": "string", "description": "snake_case entity name, e.g. issue, comment, issue_sla" },
        "id": { "type": "string", "format": "uuid" },
        "key": { "type": ["string", "null"], "description": "human key, e.g. DQ-123" },
        "version": { "type": ["integer", "null"], "description": "entity.version after the change" }
      }
    },
    "scope": {
      "type": "object", "additionalProperties": false,
      "description": "routing hints used for team-scoped webhooks, queue group keys, realtime channels",
      "properties": {
        "team_id": { "type": ["string", "null"], "format": "uuid" },
        "project_id": { "type": ["string", "null"], "format": "uuid" },
        "issue_id": { "type": ["string", "null"], "format": "uuid" },
        "customer_id": { "type": ["string", "null"], "format": "uuid" },
        "user_id": { "type": ["string", "null"], "format": "uuid", "description": "set for user-private events (notifications, favorites, prefs)" }
      }
    },
    "actor": {
      "type": "object", "additionalProperties": false, "required": ["type"],
      "properties": {
        "type": { "enum": ["user", "customer", "guest", "app", "rule", "loop", "integration", "importer", "sync", "system", "anonymous"] },
        "id": { "type": ["string", "null"], "format": "uuid", "description": "user/app_user/rule/integration/connector/job id; null for system and anonymous" },
        "on_behalf_of": { "type": ["string", "null"], "format": "uuid", "description": "OAuth actor authorization, rule run_as, or macro owner" }
      }
    },
    "occurred_at": { "type": "string", "format": "date-time" },
    "sync_id": { "type": ["integer", "null"], "description": "workspace-monotonic; null only for instance_* events" },
    "seq": { "type": "integer", "minimum": 0, "description": "order inside the transaction" },
    "chain_id": { "type": "string", "format": "uuid" },
    "depth": { "type": "integer", "minimum": 0, "maximum": 10 },
    "chain_rules": { "type": "array", "items": { "type": "string", "format": "uuid" }, "maxItems": 10 },
    "origin": {
      "type": "object", "additionalProperties": false, "required": ["type"],
      "properties": {
        "type": { "enum": ["ui", "api", "mcp", "cli", "rule", "loop", "import", "sync", "git", "chat", "email", "portal", "scheduler", "system", "undo", "macro", "publish"] },
        "ref_id": { "type": ["string", "null"], "format": "uuid", "description": "rule_id, job_id, connector_id, integration_id, macro_id, publish version id" },
        "client": { "type": ["string", "null"], "description": "sdk/cli/ua string" }
      }
    },
    "visibility": { "enum": ["internal", "customer"], "description": "customer = a customer-safe projection exists (section 7); internal = never leaves staff audience" },
    "audience": {
      "type": "object", "additionalProperties": false,
      "description": "computed at emit time from the entity snapshot; consumers do not re-query visibility",
      "properties": {
        "internal": { "type": "boolean" },
        "customer_ids": { "type": "array", "items": { "type": "string", "format": "uuid" }, "description": "customer orgs allowed (org mode or filter match)" },
        "contact_ids": { "type": "array", "items": { "type": "string", "format": "uuid" }, "description": "extra contacts in own mode" },
        "shared_user_ids": { "type": "array", "items": { "type": "string", "format": "uuid" }, "description": "guests the item is shared with" },
        "public": { "type": "boolean", "description": "KB article, release notes, shared roadmap" }
      }
    },
    "internal_fields": { "type": "array", "items": { "type": "string" }, "description": "JSON pointers inside payload that the customer projection must drop (hidden by field_configs at emit time)" },
    "cfg": { "type": ["string", "null"], "format": "uuid", "description": "published config_version used to compute projections" },
    "suppress": { "type": "array", "items": { "enum": ["notifications", "rules", "webhooks", "sla", "sync", "analytics"] }, "uniqueItems": true },
    "payload": { "type": "object", "description": "snapshot or event-specific fields, section 3" },
    "payload_ref": { "type": ["string", "null"], "description": "S3 key when payload exceeds 200 KB" },
    "updated_from": { "type": ["object", "null"], "description": "map field -> previous value, only for changed fields, only on update-type events" },
    "idempotency_key": { "type": "string", "maxLength": 200 },
    "request_id": { "type": ["string", "null"] }
  }
}
```
Rules: `payload` for `*.created` and `*.updated` rollups is the **entity snapshot** (field list given once per entity in section 3) as the public API would return it (snake_case, rich text as `{text}`); `updated_from` holds previous values of exactly the keys in `payload.changed`. Fine-grained events carry only their own fields (and `issue_ref`). Timestamps ISO-8601 UTC. IDs UUID. `internal_fields` and `audience` are never forwarded to consumers outside the platform (webhook bodies are rebuilt, section 4.1).

`IssueRef` (reused below): `issue_id uuid, identifier str, team_id uuid, issue_type_id uuid`.

---
## 3. Catalogue

### 3.0 Legend, defaults and snapshots

Columns: **Event** | **Trigger · emitter module** | **Payload extras · `updated_from`** (beyond the entity snapshot) | **Vis** | **WH** (webhook `Resource/action`) | **NT · RL** (notification types, rule triggers) | **Other** consumers | **Keys** (`IK · OS · Store`).

| Code | Meaning |
|---|---|
| Vis `I` | internal only (`visibility=internal`, `audience.internal=true`, customers never) |
| Vis `C:P-x` | customer-visible through projection profile `P-x` (section 7), subject to the entity's customer-visibility predicate |
| WH `→Issue/update` | not sent on its own, represented by the rollup `issue.updated` of the same transaction |
| WH `—` | no webhook |
| Other `RT` | writes a `change_log` row (SSE invalidation, `/v1/sync`); type and channel in 4.4 |
| Other `AN` | analytics topic; `SY` sync-out; `SLA` sla engine; `IX` search/embedding index; `RU` rollups; `PS` public-site renderer; `CI` cache invalidation; `VM` view matcher; `VZ` visibility recompute; `AU` audit row in the transaction; `SIEM` stream to audit sinks |
| IK `V` | `type:entity_id:entity_version` |
| IK `A` | `type:entity_id:related_id:sync_id` (association events) |
| IK `N` | `type:entity_id:sync_id` (no version) |
| IK `T` | timer occurrence `type:entity_id:due_epoch_s[:step]` |
| IK `X` | external id `type:source:external_delivery_id` (email Message-ID, git delivery id, `Webhook-Id`, connector event id) |
| OS | ordering scope: `E` entity, `I` issue (all events with `scope.issue_id`), `T` team, `U` user, `C` customer, `P` project, `J` job, `W` workspace, `N` none |
| Store `IE` | `issue_events` (kept for the life of the issue, monthly partitions, optional cold archive after 24 months) |
| Store `AL` | `audit_log` (plan retention) |
| Store `OB` | outbox only (7 days after relay) plus `change_log` (30 days); no durable history |
| Store `<table>` | the entity's own log table with its own retention (stated) |

Defaults used throughout: emitter module names are Go packages (`issues`, `comments`, `files`, `workflow`, `fields`, `identity`, `planning`, `views`, `dashboards`, `content`, `desk`, `sla`, `rules`, `webhooks`, `notify`, `integrations`, `importer`, `syncer`, `exporter`, `translation`, `billing`, `platform`) living in the domain files of `data-model/00-conventions.md` section 1. Fine-grained issue events never write `change_log`; only the rollup does. `actor` is whoever caused the change; timer events use `actor.type = system`, `origin.type = scheduler`. Unless a row says otherwise, events write `AU` only when marked, and webhooks never fire for internal-only rows.

Snapshot field lists (types as in the public API; used by `*.created` and rollup `*.updated`):
```
IssueSnap: id uuid, identifier str, number int, team_id uuid, issue_type_id uuid, title str,
  description {text}, acceptance_criteria {text}, resolution_notes {text}, resolution str?,
  status_id uuid, status_category enum(triage,backlog,unstarted,started,completed,canceled),
  priority int(0-4), assignee_ids uuid[], primary_assignee_id uuid?, reporter_id uuid?,
  label_ids uuid[], component_ids uuid[], project_id uuid?, milestone_id uuid?, cycle_id uuid?,
  parent_id uuid?, estimate num?, original_estimate_s int?, remaining_estimate_s int?, time_spent_s int,
  start_date date?, due_date date?, affects_version_ids uuid[], fix_version_ids uuid[], environment str?,
  custom_fields json, role_fields json, customer_id uuid?, requester_contact_id uuid?,
  is_visible_to_customer bool, origin {kind enum(native,imported,synced), source str?, external_id str?, url str?},
  sla_due_at ts?, sort_key str, version int, url str, created_at ts, updated_at ts, archived_at ts?, deleted_at ts?
CommentSnap: id, target_type enum(issue,document,project_update,kb_article,customer_note), target_id, issue_id?,
  parent_comment_id?, thread_root_id?, body {text}, visibility enum(internal,external), author_type enum(user,customer,app,rule,integration,system),
  author_id, source enum(ui,api,email,slack,teams,portal,rule,macro,canned,import,sync), canned_response_id?, anchor {from int,to int,quote str}?,
  is_inline bool, is_resolved bool, mention_user_ids uuid[], mention_issue_ids uuid[], attachment_ids uuid[], email_message_id?, version, created_at, updated_at, edited_at?
AttachmentSnap: id, issue_id, kind enum(file,image,link,email,git,sync), file_id?, url?, title, mime?, size_bytes?, visibility enum(internal,customer), uploaded_by, source, scan_status enum(pending,clean,infected,error,skipped), created_at
WorklogSnap: id, issue_id, user_id, time_spent_s int, started_at ts, description {text}, visibility enum(internal,customer), version, created_at
ProjectSnap: id, slug, name, description {text}, status enum(backlog,planned,started,paused,completed,canceled), health enum(on_track,at_risk,off_track)?,
  priority int, lead_id?, member_ids uuid[], team_ids uuid[], label_ids uuid[], start_date?, target_date?, progress_pct num, progress_mode enum(count,estimate), version, url, created_at, updated_at, archived_at?
CycleSnap: id, team_id, number int, name?, starts_at, ends_at, cooldown_ends_at?, state enum(upcoming,current,cooldown,completed), scope int, completed_scope int, version
CustomerSnap: id, name, domains str[], tier_id?, owner_user_id?, visibility_mode enum(org,own), health_score int?, sla_policy_id?, calendar_id?,
  financial {arr num, contract_start date, contract_end date, plan str}? (redacted unless webhook include_internal and permission customer.financial.read), version, created_at, updated_at
```
Other snapshots are listed in the row that introduces them.

---

### 3.1 Issue (`issues`, store `IE`, default OS `I`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `issue.created` | `POST /v1/issues`, composer (modal, inline, sub-issue, URL), triage intake, email/Slack/portal intake, rule create-issue, importer, sync, convert checklist item; `issues` | `issue IssueSnap`, `source enum(ui,api,email,slack,teams,portal,git,rule,import,sync,convert,template,macro)`, `template_id?`, `sub_issue_ids uuid[]`, `from_checklist_item_id?`; no updated_from | C:P-ISSUE (when visible to customer) | Issue/create | NT: assignment, mention · RL: issue_created | RT AN SY SLA IX VM RU | V · I · IE |
| `issue.updated` | any PATCH, batch item, inline edit, rule/sync write (one per issue per transaction); rollup built by `issues` at commit | `issue IssueSnap`, `changed str[]`; `updated_from {field: previous}` | C:P-ISSUE (dropped when no visible field changed) | Issue/update | RL: issue_updated, issue_field_changed (per entry in `changed`) | RT AN SY IX VM RU | V · I · OB |
| `issue.status_changed` | status picker, drag between columns, gate prompt retry, bulk, triage accept, git/rule/macro/cascade, duplicate; `issues` | `from_status_id, to_status_id, from_category, to_category, transition_id?, via enum(manual,gate_prompt,drag,bulk,rule,git,macro,triage,duplicate,import,customer_reopen), resolution?` · `updated_from {status_id, status_category}` | C:P-ISSUE-LITE (only if the status is visible to customers) | →Issue/update | NT: status_change, ticket_status (customer audience) · RL: issue_status_changed | SLA AN RU | V · I · IE |
| `issue.priority_changed` | priority picker, bulk, rule, triage accept, sync | `priority int, previous int` · `{priority}` | C:P-ISSUE-LITE | →Issue/update | RL: issue_field_changed (field=priority) | SLA (re-target), AN | V · I · IE |
| `issue.assignee_added` | assignee picker (multi), claim `I`, default assignee (component/team), round-robin rule, triage accept | `user_id, is_primary bool, source enum(manual,default_component,default_team,self_assign,rule,claim,triage,sync)` · `{assignee_ids}` | C:P-ISSUE-LITE (shown per `show_assignee_to_customers`) | →Issue/update | NT: assignment (to `user_id`) · RL: issue_field_changed (field=assignee) | SLA AN | A · I · IE |
| `issue.assignee_removed` | assignee picker, unassign, member removal reassign | `user_id, reason enum(manual,member_removed,rule,sync)` · `{assignee_ids}` | C:P-ISSUE-LITE | →Issue/update | NT: assignment (unassigned variant, to `user_id`) · RL: issue_field_changed | AN | A · I · IE |
| `issue.primary_assignee_changed` | mark primary in multi-assignee stack | `from_user_id?, to_user_id?` · `{primary_assignee_id}` | C:P-ISSUE-LITE | →Issue/update | RL: issue_field_changed | AN | V · I · IE |
| `issue.reporter_changed` | edit reporter | `from_user_id?, to_user_id?` · `{reporter_id}` | I | →Issue/update | RL: issue_field_changed | — | V · I · IE |
| `issue.title_changed` | inline title edit | `title str, previous_title str` · `{title}` | C:P-ISSUE-LITE | →Issue/update | RL: issue_field_changed | IX | V · I · IE |
| `issue.content_changed` | description, acceptance criteria or resolution notes autosave/edit; restore from description history | `field enum(description,acceptance_criteria,resolution_notes), content_version_id uuid, added_mention_user_ids uuid[], added_mention_issue_ids uuid[], restored_from_version_id?` · `{<field>_text_hash}` | C:P-ISSUE-LITE (if field customer-visible) | →Issue/update | NT: mention · RL: issue_field_changed | IX | V · I · IE |
| `issue.resolution_changed` | resolution picker | `resolution str?, previous str?` · `{resolution}` | C:P-ISSUE-LITE | →Issue/update | RL: issue_field_changed | AN | V · I · IE |
| `issue.label_added` | label picker, rule, template, sync | `label_id uuid, is_hide_label bool` · `{label_ids}` | I (labels customer-filtered in projection) | →Issue/update | RL: issue_field_changed (field=labels) | VZ (if hide label) | A · I · IE |
| `issue.label_removed` | label picker, rule | `label_id uuid, is_hide_label bool` · `{label_ids}` | I | →Issue/update | RL: issue_field_changed | VZ (if hide label) | A · I · IE |
| `issue.component_added` | component picker | `component_id uuid` · `{component_ids}` | C:P-ISSUE-LITE (if field visible) | →Issue/update | RL: issue_field_changed | — | A · I · IE |
| `issue.component_removed` | component picker | `component_id uuid` · `{component_ids}` | C:P-ISSUE-LITE | →Issue/update | RL: issue_field_changed | — | A · I · IE |
| `issue.project_changed` | project picker, `Shift+P` bulk, project template | `from_project_id?, to_project_id?, milestone_cleared bool` · `{project_id}` | I | →Issue/update | RL: issue_field_changed | RU AN | V · I · IE |
| `issue.milestone_changed` | milestone picker | `from_milestone_id?, to_milestone_id?` · `{milestone_id}` | I | →Issue/update | RL: issue_field_changed | RU | V · I · IE |
| `issue.cycle_changed` | cycle picker, planning drag, `Shift+C`, auto-rollover | `from_cycle_id?, to_cycle_id?, reason enum(manual,planning,rollover,bulk,move)` · `{cycle_id}` | I | →Issue/update | RL: issue_field_changed | RU AN | V · I · IE |
| `issue.parent_changed` | add/remove sub-issue, drag under parent, convert | `from_parent_id?, to_parent_id?` · `{parent_id}` | C:P-ISSUE-LITE (if parent visible) | →Issue/update | RL: issue_field_changed | RU | V · I · IE |
| `issue.type_changed` | type switch in header, bulk | `from_type_id, to_type_id, workflow_changed bool, status_mapping {from_status_id, to_status_id}?` · `{issue_type_id, status_id}` | C:P-ISSUE-LITE | →Issue/update | RL: issue_field_changed | SLA AN | V · I · IE |
| `issue.estimate_changed` | estimate picker (points, t-shirt, hours) | `estimate num?, previous num?, scale enum(points,tshirt,hours)` · `{estimate}` | I | →Issue/update | RL: issue_field_changed | RU AN | V · I · IE |
| `issue.due_date_changed` | due date picker | `due_date date?, previous date?` · `{due_date}` | C:P-ISSUE-LITE | →Issue/update | RL: issue_field_changed | AN | V · I · IE |
| `issue.field_changed` | any other field: start date, versions, environment, original/remaining estimate, role fields, custom fields | `field_key str, field_kind enum(builtin,custom,role), value json, previous json` · `{<field_key>}` | C:P-ISSUE-LITE (if field customer-visible) | →Issue/update | RL: issue_field_changed | AN | A · I · IE |
| `issue.moved` | move between teams (context menu, bulk) | `from_team_id, to_team_id, from_identifier, to_identifier, mapped_status_id, mapped_type_id` · `{team_id, identifier, number, status_id}` | C:P-ISSUE-LITE (new key) | →Issue/update | RL: issue_updated | SY (key rewrite) | V · I · IE |
| `issue.customer_changed` | customer block edit, triage accept, email intake match | `from_customer_id?, to_customer_id?, requester_contact_id?` · `{customer_id, requester_contact_id}` | I (may flip visibility) | →Issue/update | RL: issue_field_changed | SLA VZ | V · I · IE |
| `issue.visibility_changed` | "visible to customer" toggle, hide label added/removed, customer filter match change, customer changed, type default | `is_visible_to_customer bool, previous bool, cause enum(toggle,hide_label,customer_filter,customer_changed,type_default), customer_ids_before uuid[], customer_ids_after uuid[]` · `{is_visible_to_customer}` | C:P-VIS (only gains/losses of access, no content) | →Issue/update (customer audience: Issue/create when gained, Issue/remove when lost) | NT: ticket_status (customer, when gained) | RT | V · I · IE |
| `issue.triage_accepted` | accept `1` dialog | `accepted_to {team_id, issue_type_id, priority, assignee_ids, project_id, label_ids, component_ids, sla_policy_id}, note_comment_id?` | I | →Issue/update | RL: issue_updated | SLA (stop triage clock) AN | N · I · IE |
| `issue.triage_declined` | decline `2` | `reason_code str, reason_text str, notify_requester bool, comment_id?` | C:P-TRIAGE (external reason, configurable) | →Issue/update | NT: ticket_status (requester) · RL: issue_status_changed | SLA AN | N · I · IE |
| `issue.triage_snoozed` | snooze `H` in triage | `until ts` | I | — | — | — | N · I · IE |
| `issue.triage_unsnoozed` | snooze timer fires | `snoozed_at ts` | I | — | NT: system_notice (triage assignee) | — | T · I · IE |
| `issue.duplicate_marked` | mark duplicate `3` / relation of type duplicate | `original_issue_id uuid, behavior enum(move_and_link,link_only,off), subscribers_merged int` | C:P-ISSUE-LITE (original shown if visible) | →Issue/update | NT: status_change (subscribers, pointer to original) · RL: issue_status_changed | AN | V · I · IE |
| `issue.merged` | support merge tickets, undo window | `source_issue_id, target_issue_id, moved {comments, attachments, subscribers, worklogs}, undo_until ts` | C:P-ISSUE-LITE | →Issue/update (target and source) | NT: status_change (both subscriber sets) | AN IX | N · I · IE |
| `issue.merge_undone` | undo merge | `source_issue_id, target_issue_id` | C:P-ISSUE-LITE | →Issue/update | — | AN | N · I · IE |
| `issue.completed` | derived when `to_category = completed` | `completed_at ts, cycle_time_s int?, lead_time_s int, resolution?, reopen_count int` | I | →Issue/update | RL: issue_status_changed | RU AN SLA | V · I · IE |
| `issue.canceled` | derived when `to_category = canceled` | `canceled_at ts, reason enum(declined,duplicate,manual,rule)` | I | →Issue/update | RL: issue_status_changed | RU AN SLA | V · I · IE |
| `issue.reopened` | customer reopen button, staff reopen, rule | `from_category, reopened_by enum(staff,customer,rule), reopen_count int` | C:P-ISSUE-LITE | →Issue/update | NT: status_change · RL: issue_status_changed | SLA AN | V · I · IE |
| `issue.archived` | archive, team archive, auto-archive closed after N days | `reason enum(manual,auto_closed,team_archive,bulk)` · `{archived_at}` | I | →Issue/update | — | IX | V · I · IE |
| `issue.unarchived` | restore from archive | `archived_at ts` | I | →Issue/update | — | IX | V · I · IE |
| `issue.deleted` | delete (to trash, undo toast) | `purge_after ts, mode enum(trash)` · `{deleted_at}` | C:P-VIS (customer audience: remove) | Issue/remove | — | RT SY IX SLA | V · I · IE |
| `issue.restored` | undo delete / restore from trash | `deleted_at ts` | C:P-VIS | Issue/create (restore re-sends full snapshot) | — | RT IX SLA | V · I · IE |
| `issue.purged` | trash purge job after retention (default 30 days) | `counts {comments, attachments, events}` (no snapshot) | I | — | — | IX, file cleanup | N · I · OB |
| `issue.reordered` | drag in manual-sort view | `sort_key str, view_id?, group_key?` | I | — | — | RT | N · I · OB |
| `issue.batch_applied` | `POST /v1/issues/batch-update` (max 250) | `batch_id uuid, op str, requested int, succeeded int, failed int, results_ref str` | I | — | NT: system_notice (partial failure) | RT AN | U (Idempotency-Key) · J · IE |
| `issue.undo_applied` | `Mod+Z` within toast window | `undo_of enum(delete,move,status,priority,assignee,archive,merge), undone_event_ids uuid[]` | I | — | — | AN | N · I · IE |

### 3.2 Comment, reaction, checklist (`comments`, `issues`)

Comments on issues store `IE` (scope.issue_id); comments on documents, project updates, KB articles and customer notes store `comments` table (retention with the parent).

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `comment.created` | composer (Send, Send & set status, macro, canned), reply, inline comment, email reply, Slack/Teams thread sync, portal reply, rule action, import | `comment CommentSnap`, `is_first_staff_reply bool`, `is_customer_reply bool` | C:P-COMMENT (only `visibility=external`) | Comment/create (internal excluded unless `include_internal`) | NT: mention, reply, customer_reply (author is customer), ticket_reply (customer audience) · RL: comment_added (filter visibility, author type) | RT AN SLA IX SY chat-thread-sync | V · I · IE |
| `comment.updated` | edit inside edit window ("edited") | `comment CommentSnap`, `edited_at ts` · `{body_text_hash, mention_user_ids}` | C:P-COMMENT (external only) | Comment/update | NT: mention (new mentions only) | RT IX SY | V · I · IE |
| `comment.deleted` | delete (if allowed by `comment_settings`) | `deleted_by uuid, mode enum(author,admin)` | C:P-COMMENT | Comment/remove | retracts unread NT of this comment | RT IX | V · I · IE |
| `comment.visibility_changed` | switch internal/external after posting (permission-gated) | `from enum(internal,external), to enum(internal,external)` · `{visibility}` | C:P-COMMENT (customer audience: becomes `create` or `remove`) | default audience: Comment/create (to external) or Comment/remove (to internal); include_internal: Comment/update | NT: reply (customer, when to external) | RT SLA | V · I · IE |
| `comment.resolved` | resolve thread | `thread_root_id uuid, resolved_by uuid` · `{is_resolved}` | C:P-COMMENT | Comment/update | NT: reply (thread author) | RT | V · I · IE |
| `comment.unresolved` | reopen thread | `thread_root_id uuid` · `{is_resolved}` | C:P-COMMENT | Comment/update | — | RT | V · I · IE |
| `reaction.added` | emoji react on comment, issue, project update, doc comment | `reaction {id, target_type enum(comment,issue,project_update), target_id, emoji str, user_id}` | C:P-REACTION (target visible) | Reaction/create | — (no default notification) | RT | A · I · IE |
| `reaction.removed` | remove reaction | same as above | C:P-REACTION | Reaction/remove | — | RT | A · I · IE |
| `checklist_item.created` | add checklist line | `item {id, issue_id, text str, is_done bool, assignee_id?, sort_key}` | I | →Issue/update (checklist progress) | — | RT | V · I · IE |
| `checklist_item.updated` | edit text, reorder, assign | `item …` · `{text, sort_key, assignee_id}` | I | →Issue/update | — | RT | V · I · IE |
| `checklist_item.completed` | tick | `item …, completed_by` | I | →Issue/update | — | RT | V · I · IE |
| `checklist_item.uncompleted` | untick | `item …` | I | →Issue/update | — | RT | V · I · IE |
| `checklist_item.deleted` | remove line | `item_id uuid` | I | →Issue/update | — | RT | V · I · IE |
| `checklist_item.converted` | convert item to sub-issue `Shift+O` | `item_id, sub_issue_id` | I | →Issue/update | — | RT | A · I · IE |

### 3.3 Attachment and file (`files`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `file.upload_completed` | `POST /v1/files/complete` after presigned upload, email attachment save, import re-host | `file {id, size_bytes, mime, sha256, storage_key, uploaded_by, source enum(ui,paste,camera,email,import,api)}` | I | — | — | scanner hook, text extraction (Phase 2) | N · N · `files` |
| `file.scan_completed` | scanner (noop first, ClamAV/GuardDuty later) | `file_id, result enum(clean,infected,error,skipped), engine str` | I | — | NT: system_notice (uploader, admins when infected) | AU (infected) | N · E · `files` |
| `file.text_extracted` | PDF/doc text extraction (Phase 2, no OCR) | `file_id, chars int, truncated bool` | I | — | — | IX | N · E · OB |
| `file.deleted` | attachment removed, retention purge, export expiry | `file_id, reason enum(attachment_removed,retention,export_expired,issue_purged)` | I | — | — | storage cleanup | N · E · `files` |
| `attachment.created` | upload on issue, paste image, link added, email attach, git link as attachment, sync | `attachment AttachmentSnap` | C:P-ATTACH (only `visibility=customer`) | Attachment/create (git PRs use kind `git`) | RL: issue_updated | RT AN | V · I · IE |
| `attachment.updated` | rename, change title | `attachment AttachmentSnap` · `{title}` | C:P-ATTACH | Attachment/update | — | RT | V · I · IE |
| `attachment.visibility_changed` | internal/customer toggle | `from, to enum(internal,customer)` · `{visibility}` | C:P-ATTACH (customer audience: create or remove) | create/remove by audience, else Attachment/update | — | RT | V · I · IE |
| `attachment.removed` | delete attachment | `attachment_id, file_id?` | C:P-ATTACH | Attachment/remove | — | RT | V · I · IE |

### 3.4 Worklog, subscriber, relation (`issues`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `worklog.created` | Worklog tab, inline "Log time", `W`, API | `worklog WorklogSnap`, `remaining_estimate_adjusted_s int?` | C:P-WORKLOG (only `visibility=customer` and team allows) | Worklog/create | RL: issue_field_changed (time_spent) | RT AN | V · I · IE |
| `worklog.updated` | edit entry | `worklog WorklogSnap` · `{time_spent_s, started_at, description}` | C:P-WORKLOG | Worklog/update | — | RT AN | V · I · IE |
| `worklog.deleted` | delete entry | `worklog_id, time_spent_s` | C:P-WORKLOG | Worklog/remove | — | RT AN | V · I · IE |
| `subscriber.added` | subscribe `Shift+S`, manage `Shift+W`, auto (creator, assignee, mention, commenter), duplicate merge, rule | `issue_id, user_id, reason enum(manual,creator,assignee,mention,commenter,duplicate_merge,rule,api)` | I | — | — | RT (user channel) | A · I · IE |
| `subscriber.removed` | unsubscribe `Shift+S` (also from inbox), member removal | `issue_id, user_id, reason enum(manual,inbox,member_removed,rule)` | I | — | — | RT (user channel) | A · I · IE |
| `issue_relation.created` | add blocks/blocked by/relates/duplicate | `relation {id, type enum(blocks,blocked_by,relates,duplicate), issue_id, related_issue_id, created_by}` | C:P-RELATION (both ends visible) | IssueRelation/create | RL: issue_updated | RT | V · I · IE |
| `issue_relation.deleted` | remove relation | `relation_id, type, issue_id, related_issue_id` | C:P-RELATION | IssueRelation/remove | — | RT | V · I · IE |

### 3.5 Label, component, issue type, template (`issues`, `workflow`)

Store `AL` for config-level rows unless stated; webhooks follow 12-api (IssueLabel, Component).

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `label.created` | Labels admin page, inline create in picker | `label {id, name, color, scope enum(workspace,team), team_id?, parent_label_id?, description?, is_customer_visible bool}` | C:P-LABEL (only if `is_customer_visible`) | IssueLabel/create | — | RT AU | V · W · AL |
| `label.updated` | rename, recolour, move scope, toggle customer visibility | `label …` · changed fields | C:P-LABEL | IssueLabel/update | — | RT AU | V · W · AL |
| `label.archived` | archive label | `label_id` | I | IssueLabel/update | — | RT AU | V · W · AL |
| `label.deleted` | delete label (removes from N issues via job) | `label_id, affected_issue_count int, job_id` | I | IssueLabel/remove | — | RT AU | V · W · AL |
| `component.created` | Components admin, issue picker | `component {id, team_id, name, description?, lead_id?, default_assignee_id?}` | C:P-COMPONENT (if field visible) | Component/create | — | RT AU | V · T · AL |
| `component.updated` | edit (lead, default assignee) | `component …` · changed fields | C:P-COMPONENT | Component/update | — | RT AU | V · T · AL |
| `component.archived` | archive | `component_id` | I | Component/update | — | RT AU | V · T · AL |
| `component.deleted` | delete (issues keep history) | `component_id, affected_issue_count` | I | Component/remove | — | RT AU | V · T · AL |
| `issue_type.created` | Issue types admin (workspace-level) | `type {id, name, plural, icon, color, level int, allowed_parent_ids, allowed_child_ids}` | I | — | — | RT CI AU | V · W · AL |
| `issue_type.updated` | edit | `type …` · changed fields | I | — | — | RT CI AU | V · W · AL |
| `issue_type.archived` | archive | `type_id` | I | — | — | RT CI AU | V · W · AL |
| `issue_type.team_enabled` | enable type for a team, choose workflow | `type_id, team_id, workflow_id` | I | — | — | RT CI AU | A · T · AL |
| `issue_type.team_disabled` | disable type for a team | `type_id, team_id` | I | — | — | RT CI AU | A · T · AL |
| `issue_template.created` | template editor | `template {id, scope, team_id?, issue_type_id?, name, defaults json}` | I | — | — | CI AU | V · W · AL |
| `issue_template.updated` | edit | `template …` | I | — | — | CI AU | V · W · AL |
| `issue_template.deleted` | delete | `template_id` | I | — | — | CI AU | V · W · AL |

### 3.6 Workflow, status, transition, gate, field (`workflow`, `fields`)

Edits to workflows, fields, roles and rules live in a **draft** and emit nothing until published (drafts are private config, no outbox). Publishing emits `config_version.published` plus the object-level events below in the same transaction (`origin.type = publish`, `origin.ref_id = version id`).

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `workflow.created` | new or cloned workflow (statuses copied with new ids) | `workflow {id, name, team_ids, issue_type_ids, status_count int, cloned_from_id?}` | I | — | — | CI AU | V · W · AL |
| `workflow.updated` | rename, team/type binding, transition mode change (free/strict), duplicate behaviour | `workflow …` · changed fields | I | — | — | CI AU | V · W · AL |
| `workflow.deleted` | delete unused workflow | `workflow_id` | I | — | — | CI AU | V · W · AL |
| `status.created` | add status | `status {id, workflow_id, name, category enum(triage,backlog,unstarted,started,completed,canceled), color, pauses_sla bool, is_default bool, is_duplicate bool, sort_key}` | I | — | — | RT CI AU | V · W · AL |
| `status.updated` | rename, recolour, category, SLA-pause flag | `status …` · changed fields | I | — | — | RT CI SLA (pause flag) AU | V · W · AL |
| `status.reordered` | drag/`Alt+Up/Down` | `workflow_id, order uuid[]` | I | — | — | RT CI | N · W · AL |
| `status.deleted` | delete/archive with replacement per category | `status_id, replacement_status_id, affected_issue_count int, job_id` | I | — | NT: system_notice (admin, when job finishes) | CI AU | V · W · AL |
| `status.visibility_changed` | status visibility per team/role/group | `status_id, team_id, hidden_for {role_ids, group_ids}` | I | — | — | RT CI AU | V · T · AL |
| `transition.updated` | transition matrix cell, allowed roles/groups, required comment (applied at publish) | `workflow_id, from_status_id, to_status_id, allowed {role_ids, group_ids}?, gate_ids uuid[], required_comment bool` | I | — | — | CI AU | A · W · AL |
| `gate.created` | add gate to a transition (published) | `gate {id, transition {from_status_id, to_status_id}, type enum(required_fields,role_in,pr_merged), config json, message_i18n json}` | I | — | — | CI AU | V · W · AL |
| `gate.updated` | edit gate | `gate …` | I | — | — | CI AU | V · W · AL |
| `gate.deleted` | remove gate | `gate_id` | I | — | — | CI AU | V · W · AL |
| `gate.failed` | transition blocked (422 `gate_failed`) | `IssueRef, transition {from_status_id, to_status_id}, gate_id, gate_type, missing [{field str, reason str}], via enum(ui,drag,api,bulk,rule,git,macro,import), prompt_issued bool` | I | — | NT: system_notice (actor of root chain when `via` is not interactive) | AN | N · I · OB |
| `gate.bypassed` | importer private path with `bypass_gates` | `job_id, gate_ids uuid[], issue_count int` | I | — | — | AU AN | N · J · AL |
| `field.created` | Fields admin: custom field, role field | `field {id, key, type enum(text,number,date,checkbox,url,select,multiselect,user,multiuser,issue_ref,project_ref,file), kind enum(custom,role), options json?, validation json?}` | I | — | — | CI AU | V · W · AL |
| `field.updated` | edit label, options, validation, allowed roles | `field …` · changed fields | I | — | — | CI AU | V · W · AL |
| `field.archived` | archive | `field_id` | I | — | — | CI AU | V · W · AL |
| `field.restored` | unarchive | `field_id` | I | — | — | CI AU | V · W · AL |
| `field.type_converted` | convert job finished | `field_id, from_type, to_type, converted int, failed int, job_id` | I | — | NT: system_notice (admin) | CI AU | N · W · AL |
| `field.backfill_completed` | backfill when making required | `field_id, mode enum(set_value,exempt), updated_count int, job_id` | I | — | NT: system_notice (admin) | AU | N · W · AL |
| `field_config.updated` | matrix cell applied at publish (visible, required mode, customer visible/editable, edit permission, label, default, position, placement) | `scope {level enum(workspace,team,issue_type,team_type), team_id?, issue_type_id?}, field_key, changes json` | I | — | — | CI AU | A · W · AL |
| `role_field_default.updated` | team or project default people per role field | `scope enum(team,project), scope_id, field_key, user_ids uuid[]` | I | — | — | CI AU | A · W · AL |

### 3.7 Team (`identity`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `team.created` | Teams admin, blueprint apply | `team {id, key, name, icon, color, is_private bool, parent_team_id?, timezone?, language?}` | I | — | — | RT CI AU | V · W · AL |
| `team.updated` | General tab edit | `team …` · changed fields | I | — | — | RT CI AU | V · W · AL |
| `team.key_changed` | key change (confirmed, impact shown) | `from_key, to_key, redirected_issue_count int` | I | — | — | CI AU SY | V · W · AL |
| `team.reparented` | sub-team move with inheritance preview | `from_parent_id?, to_parent_id?, inherit {workflow, cycles, labels, templates, sla}` | I | — | — | CI AU | V · W · AL |
| `team.visibility_changed` | private/public toggle | `is_private bool` | I | — | — | RT CI AU | V · W · AL |
| `team.archived` | archive team with chosen issue handling | `team_id, issue_handling enum(move,readonly), target_team_id?, job_id` | I | — | NT: system_notice (admin on job end) | RT AU | V · W · AL |
| `team.restored` | unarchive | `team_id` | I | — | — | RT AU | V · W · AL |
| `team.member_added` | Members tab, invitation accepted with team | `team_id, user_id, team_role enum(owner,member)` | I | — | — | RT CI AU | A · T · AL |
| `team.member_removed` | remove | `team_id, user_id` | I | — | — | RT CI AU | A · T · AL |
| `team.member_role_changed` | owner/member | `team_id, user_id, from, to` | I | — | — | CI AU | A · T · AL |

### 3.8 Project, milestone, project update (`planning`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `project.created` | create `C` in project list, template, roadmap | `project ProjectSnap`, `template_id?` | I | Project/create | NT: mention · RL: (loop Phase 4) project_created | RT AN IX | V · P · `project_events` |
| `project.updated` | edit properties (rollup) | `project ProjectSnap`, `changed str[]` · `updated_from` | I | Project/update | — | RT AN IX SY | V · P · OB |
| `project.status_changed` | status picker | `from, to enum(backlog,planned,started,paused,completed,canceled)` · `{status}` | I | →Project/update | NT: project_update (members, subscribers) · RL: (loop) project_status_changed | AN | V · P · `project_events` |
| `project.health_changed` | update post, manual, auto-suggest accepted | `from?, to enum(on_track,at_risk,off_track), source enum(update_post,manual,auto)` | I | →Project/update | NT: project_update | AN | V · P · `project_events` |
| `project.lead_changed` | lead picker | `from_user_id?, to_user_id?` | I | →Project/update | NT: assignment (new lead) | — | V · P · `project_events` |
| `project.dates_changed` | edit dates, roadmap drag (audited) | `start_date?, target_date?, previous {start_date, target_date}, via enum(form,roadmap_drag)` | I | →Project/update | NT: project_update | AU AN | V · P · AL |
| `project.member_added` | add member | `user_id, role str?` | I | →Project/update | NT: assignment | — | A · P · `project_events` |
| `project.member_removed` | remove member | `user_id` | I | →Project/update | — | — | A · P · `project_events` |
| `project.dependency_added` | project A blocks B | `project_id, other_project_id, type enum(blocks,blocked_by), date_conflict bool` | I | →Project/update | NT: project_update (leads) | — | A · P · `project_events` |
| `project.dependency_removed` | remove dependency | `project_id, other_project_id` | I | →Project/update | — | — | A · P · `project_events` |
| `project.resource_added` | link/file under Resources | `resource {id, kind enum(link,file), title, url?, file_id?}` | I | →Project/update | — | — | V · P · `project_events` |
| `project.resource_removed` | remove resource | `resource_id` | I | →Project/update | — | — | V · P · `project_events` |
| `project.progress_recomputed` | rollups after issue changes (scope-change aware) | `progress_pct num, previous num, scope_count int, completed_count int, scope_changed_since_start int` | I | — | — | RT AN | N · P · OB |
| `project.archived` | archive | `project_id` | I | →Project/update | — | RT IX | V · P · `project_events` |
| `project.unarchived` | restore | `project_id` | I | →Project/update | — | RT IX | V · P · `project_events` |
| `project.deleted` | delete | `project_id` | I | Project/remove | — | RT IX | V · P · `project_events` |
| `project.restored` | undo delete | `project_id` | I | Project/create | — | RT IX | V · P · `project_events` |
| `milestone.created` | add milestone | `milestone {id, project_id, name, target_date?, sort_key, progress_pct}` | I | Milestone/create | — | RT | V · P · `project_events` |
| `milestone.updated` | edit, reorder | `milestone …` · changed fields | I | Milestone/update | — | RT | V · P · `project_events` |
| `milestone.deleted` | delete (issues keep project) | `milestone_id` | I | Milestone/remove | — | RT | V · P · `project_events` |
| `project_update.created` | post update (health, body, mentions) | `update {id, project_id, author_id, health, body {text}, mention_user_ids}` | I | ProjectUpdate/create | NT: project_update (members, subscribers), mention · RL: (loop) project_update_posted | RT AN | V · P · `project_events` |
| `project_update.updated` | edit | `update …` | I | ProjectUpdate/update | NT: mention (new) | RT | V · P · `project_events` |
| `project_update.deleted` | delete | `update_id` | I | ProjectUpdate/remove | — | RT | V · P · `project_events` |

`project_events` is the planning domain's history table (with the project's lifetime); the project's Updates feed is separate (`project_update.*`).

### 3.9 Cycle (`planning`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `cycle.created` | auto-create N ahead (timer), manual create | `cycle CycleSnap`, `source enum(auto,manual)` | I | Cycle/create | RL: (loop) cycle_created | RT AN | V · T · `cycle_events` |
| `cycle.updated` | edit name/dates | `cycle CycleSnap` · changed fields | I | Cycle/update | — | RT | V · T · `cycle_events` |
| `cycle.started` | start timer | `cycle_id, state_from, state_to` | I | →Cycle/update | NT: system_notice (team, optional) · RL: (loop) cycle_started | RT AN | T · T · `cycle_events` |
| `cycle.cooldown_started` | end date reached with cooldown on | `cycle_id, cooldown_ends_at` | I | →Cycle/update | — | RT | T · T · `cycle_events` |
| `cycle.completed` | end timer or manual complete | `cycle_id, summary {completed int, rolled_over int, moved_to_backlog int, kept int, scope_added int, scope_removed int, velocity num}, rollover_mode enum(auto,manual), undo_until ts, review_document_id?` | I | →Cycle/update | NT: system_notice (team) · RL: (loop) cycle_completed | RT AN RU | T · T · `cycle_events` |
| `cycle.completion_undone` | undo within 24 h | `cycle_id` | I | →Cycle/update | — | RT AN | N · T · `cycle_events` |
| `cycle.deleted` | delete | `cycle_id` | I | Cycle/remove | — | RT | V · T · `cycle_events` |
| `cycle.snapshot_taken` | daily snapshot timer (`cycle_snapshots`) | `cycle_id, day date, scope int, completed int, started int, capacity num?` | I | — | — | AN | T · T · `cycle_snapshots` |
| `capacity.updated` | member capacity edit in planning view | `cycle_id?, user_id, capacity num, previous num, unit enum(points,hours)` | I | — | — | RT | A · T · `cycle_events` |

### 3.10 Release (`planning`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `release.created` | create release/version | `release {id, team_id?, project_id?, name, state enum(planned,in_progress,released,archived), release_date?, progress_pct, notes {text}?}` | I | Release/create | RL: (loop) release_created | RT | V · T · `release_events` |
| `release.updated` | edit | `release …` · changed fields | I | Release/update | — | RT | V · T · `release_events` |
| `release.state_changed` | planned, in progress, released, archived | `from, to` | I | →Release/update | RL: (loop) release_state_changed | RT AN | V · T · `release_events` |
| `release.released` | state becomes `released` (derived) | `released_at ts, issue_count int, unresolved_count int` | I | →Release/update | NT: system_notice (owner) | RT AN | V · T · `release_events` |
| `release.issues_moved` | "move unresolved to next release" | `from_release_id, to_release_id, issue_count int, job_id?` | I | — | — | RT | N · T · `release_events` |
| `release.notes_updated` | edit release notes (rich text) | `release_id, notes {text}` | I | →Release/update | — | RT | V · T · `release_events` |
| `release.notes_published` | publish notes page, optional Slack/Teams/email | `release_id, url str, audience enum(internal,customers,public), posted_to str[]` | C:P-RELNOTES (audience customers/public) | →Release/update | NT: release_notes (+, customer contacts who opted in) | PS RT | N · T · `release_events` |
| `release.deleted` | delete | `release_id` | I | Release/remove | — | RT | V · T · `release_events` |

### 3.11 Document and knowledge base (`content`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `document.created` | new doc, template, cycle review note | `document {id, title, parent_document_id?, scope_type enum(workspace,team,project,cycle), scope_id?, template_id?, author_id, version}` | I | Document/create | NT: mention | RT IX | V · E · `doc_events` |
| `document.updated` | title, metadata, move in tree | `document …` · `{title, parent_document_id, sort_key}` | I | Document/update | — | RT IX | V · E · `doc_events` |
| `document.content_saved` | collaboration snapshot compaction, debounced 60 s | `document_id, snapshot_version int, editor_ids uuid[], added_mention_user_ids uuid[], linked_issue_ids uuid[]` | I | →Document/update (debounced) | NT: mention | RT IX | N · E · `doc_events` |
| `document.version_created` | named or periodic version | `document_id, version_id, label str?` | I | — | — | — | N · E · `doc_events` |
| `document.version_restored` | restore from history | `document_id, version_id` | I | →Document/update | — | RT IX | N · E · `doc_events` |
| `document.deleted` | delete | `document_id` | I | Document/remove | — | RT IX | V · E · `doc_events` |
| `document.restored` | undo | `document_id` | I | Document/create | — | RT IX | V · E · `doc_events` |
| `doc_template.created` / `doc_template.updated` / `doc_template.deleted` | doc template editor | `template {id, name, scope}` | I | — | — | CI AU | V · W · AL |
| `kb_category.created` | KB admin | `category {id, name, slug, parent_id?, audience enum(public,customers,internal), sort_key}` | C:P-KB (audience) | — | — | PS RT | V · W · `kb_events` |
| `kb_category.updated` | edit, reorder | `category …` | C:P-KB | — | — | PS RT | V · W · `kb_events` |
| `kb_category.deleted` | delete | `category_id` | C:P-KB | — | — | PS RT | V · W · `kb_events` |
| `kb_article.created` | new article (draft) | `article {id, category_id, slug, title, language, translation_group_id?, audience enum(public,customers,internal), status, owner_id, review_due_at?, version}` | I (draft) | KbArticle/create (published only) | — | RT IX | V · E · `kb_events` |
| `kb_article.updated` | edit content/metadata | `article …` · changed fields | C:P-KB (when published) | KbArticle/update (published only) | — | RT IX PS | V · E · `kb_events` |
| `kb_article.status_changed` | draft, in_review, published, unpublished, archived | `from, to, reviewer_id?` | I | →KbArticle/update | NT: system_notice (reviewers on `in_review`; owner on result) | RT | V · E · `kb_events` |
| `kb_article.published` | publish now or scheduled publish fires | `article_id, version_id, url str, audience` | C:P-KB | KbArticle/create (first publish) or update | — | PS IX RT | V · E · `kb_events` |
| `kb_article.unpublished` | unpublish/archive | `article_id` | C:P-KB (remove) | KbArticle/remove | — | PS IX RT | V · E · `kb_events` |
| `kb_article.publish_scheduled` | set scheduled publish | `article_id, publish_at ts` | I | — | — | — | V · E · `kb_events` |
| `kb_article.version_created` | save version | `article_id, version_id` | I | — | — | — | N · E · `kb_events` |
| `kb_article.version_restored` | restore | `article_id, version_id` | I | →KbArticle/update | — | RT IX | N · E · `kb_events` |
| `kb_article.translation_linked` | add translation, machine draft then review | `article_id, group_id, language, machine_drafted bool` | I | — | — | RT | A · E · `kb_events` |
| `kb_article.review_due` | review-due date timer | `article_id, owner_id, due_at` | I | — | NT: system_notice (owner) | — | T · E · `kb_events` |
| `kb_article.deleted` | delete | `article_id` | C:P-KB | KbArticle/remove | — | PS IX RT | V · E · `kb_events` |
| `kb_feedback.submitted` | helpful / not helpful with comment | `article_id, helpful bool, comment {text}?, user_id?, session_id?` | I | — | — | AN | N · E · `kb_events` |
| `kb_deflection.recorded` | "this solved it" during ticket draft | `article_id, session_id, resolved bool` | I | — | — | AN | N · N · `kb_events` |
| `kb_search.logged` | KB search, including no-result searches (analytics only, batched, not via outbox) | `query_hash str, query str, results int, audience enum(public,customers,internal)` | I | — | — | AN | N · N · analytics only |

### 3.12 View, favorite, share link, dashboard, report (`views`, `dashboards`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `view.created` | save view `Alt+V` | `view {id, name, entity_type enum(issue,project,customer), scope enum(personal,team,workspace), team_id?, owner_id, filter json, display json, version}` | I (C:P-VIEW when shared with a customer org) | — | — | RT | V · E · `view_events` |
| `view.updated` | filter/display/name edit (creates a version) | `view …`, `version_id` · changed fields | I | — | — | RT VM | V · E · `view_events` |
| `view.deleted` | delete | `view_id` | I | — | — | RT | V · E · `view_events` |
| `view.shared` | share with people, groups, roles, teams, workspace, customer orgs | `view_id, grants_added [{principal_type, principal_id, rights enum(view,edit)}], grants_removed [...]` | I | — | — | RT | N · E · `view_events` |
| `view.version_restored` | restore version | `view_id, version_id` | I | — | — | RT | N · E · `view_events` |
| `view.subscribed` | subscribe to new matches | `view_id, user_id, channel_pref enum(inbox,email,slack,digest)` | I | — | — | RT (user channel) | A · U · `view_events` |
| `view.unsubscribed` | unsubscribe | `view_id, user_id` | I | — | — | RT (user channel) | A · U · `view_events` |
| `view.pinned` | pin as team tab or sidebar item | `view_id, target enum(team_tab,sidebar), team_id?` | I | — | — | RT | A · E · `view_events` |
| `view.unpinned` | unpin | same | I | — | — | RT | A · E · `view_events` |
| `view.new_match` | matcher finds new items for subscribers (batched) | `view_id, user_id, entity_type, entity_ids uuid[], window_s int` | I | — | NT: view_match (+) | — | T · U · OB |
| `favorite.added` | `Shift+F`, drag to sidebar | `favorite {user_id, target_type enum(issue,view,project,dashboard,team,document), target_id, sort_key}` | I | — | — | RT (user channel) | A · U · OB |
| `favorite.removed` | `Shift+F` | same | I | — | — | RT (user channel) | A · U · OB |
| `favorite.reordered` | drag reorder | `user_id, order uuid[]` | I | — | — | RT (user channel) | N · U · OB |
| `share_link.created` | share link on view, roadmap, dashboard, issue, TV mode, release notes | `link {id, resource_type enum(view,roadmap,dashboard,issue,tv,release_notes), resource_id, expires_at?, restricted_customer_id?, hide_fields bool, public_snapshot bool}` (token never in event) | I | — | — | AU PS (roadmap/notes) | V · E · AL |
| `share_link.revoked` | revoke | `link_id` | I | — | — | AU PS | V · E · AL |
| `share_link.expired` | expiry timer | `link_id` | I | — | — | PS | T · E · `share_links` |
| `share_link.accessed` | public token opened (sampled) | `link_id, ip_hash str, country?` | I | — | — | AN | N · N · analytics only |
| `dashboard.created` | create or from role template | `dashboard {id, name, scope, owner_id, layout json, version}` | I | — | — | RT | V · E · `dashboard_events` |
| `dashboard.updated` | rename, global filters, refresh setting | `dashboard …` · changed fields | I | — | — | RT | V · E · `dashboard_events` |
| `dashboard.deleted` | delete | `dashboard_id` | I | — | — | RT | V · E · `dashboard_events` |
| `dashboard.shared` | share per user/group/role/team | `dashboard_id, grants_added, grants_removed` | I | — | — | RT | N · E · `dashboard_events` |
| `dashboard_widget.created` | add widget (max 30) | `widget {id, dashboard_id, type enum(distribution,trend,burndown,flow,sla,filter_list,customer,time,kpi), config json, position json}` | I | — | — | RT | V · E · `dashboard_events` |
| `dashboard_widget.updated` | configure, move, resize | `widget …` | I | — | — | RT | V · E · `dashboard_events` |
| `dashboard_widget.deleted` | remove | `widget_id` | I | — | — | RT | V · E · `dashboard_events` |
| `dashboard_schedule.created` | schedule email/Slack snapshot (PNG/PDF) | `schedule {id, dashboard_id, cron str, timezone, channel enum(email,slack,teams), recipients_count int, format enum(png,pdf,csv)}` | I | — | — | AU | V · E · `dashboard_events` |
| `dashboard_schedule.updated` / `dashboard_schedule.deleted` | edit/delete schedule | `schedule …` | I | — | — | AU | V · E · `dashboard_events` |
| `report_run.completed` | scheduled report sent | `schedule_id, dashboard_id, format, channel, recipients_count, status enum(sent)` | I | — | — | AN | T · E · `report_runs` |
| `report_run.failed` | send failed | `schedule_id, error_code, attempt int` | I | — | NT: system_notice (schedule owner) | — | T · E · `report_runs` |
| `rollup.recomputed` | rollup job (`daily_issue_stats`, `cycle_snapshots`, `sla_stats`, time) | `rollup enum(daily_issue_stats,cycle_snapshots,sla_stats,time), period, rows int, job_id?` | I | — | — | — | N · J · OB |

### 3.13 Customer, request, contact (`desk`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `customer.created` | create, CSV import, CRM sync, domain auto-join | `customer CustomerSnap`, `source enum(ui,api,import,crm,auto_join)` | I | Customer/create | — | RT AN IX | V · C · `customer_events` |
| `customer.updated` | edit properties (rollup) | `customer CustomerSnap`, `changed str[]` · `updated_from` | I | Customer/update | — | RT IX SY | V · C · OB |
| `customer.deleted` | delete | `customer_id` | I | Customer/remove | — | RT IX | V · C · `customer_events` |
| `customer.merged` | merge duplicates, reversible 7 days | `source_customer_id, target_customer_id, moved {contacts int, tickets int, requests int}, revert_until ts` | I | Customer/update (target), Customer/remove (source) | — | RT AU VZ | N · C · AL |
| `customer.merge_reverted` | revert merge | `source_customer_id, target_customer_id` | I | Customer/create (source), Customer/update (target) | — | RT AU VZ | N · C · AL |
| `customer.tier_changed` | tier picker | `from_tier_id?, to_tier_id?` | I | →Customer/update | RL: (SLA applicability) | SLA AN | V · C · `customer_events` |
| `customer.owner_changed` | account manager change | `from_user_id?, to_user_id?` | I | →Customer/update | NT: assignment | — | V · C · `customer_events` |
| `customer.health_changed` | health score recompute crosses a band | `score int, previous int, band enum(good,watch,at_risk), signals json` | I | →Customer/update | NT: system_notice (owner) | AN | V · C · `customer_events` |
| `customer.contract_updated` | contract fields (financial) | `contract_changed bool` (values never in payload) | I | — | — | AU | V · C · AL |
| `customer.sla_binding_changed` | SLA policy or calendar per customer/tier | `sla_policy_id?, calendar_id?, previous {sla_policy_id?, calendar_id?}` | I | →Customer/update | — | SLA | V · C · `customer_events` |
| `customer.visibility_changed` | visibility mode, per-customer filter, hide label, assignee display (settings page) | `scope enum(customer,workspace), customer_id?, mode?, filter_changed bool, hide_label_id?, assignee_display enum(names,team,hidden)?, affected_estimate int` | I | — | NT: system_notice (admin when recompute job ends) | VZ CI AU RT | N · C · AL |
| `customer.contact_added` | add contact / customer admin, domain join | `contact {id, customer_id, email, name, role enum(customer_admin,customer_user), user_id?}` | I | — | — | RT AU | V · C · `customer_events` |
| `customer.contact_updated` | edit contact, change role | `contact …` | I | — | — | RT AU | V · C · `customer_events` |
| `customer.contact_removed` | remove contact | `contact_id, customer_id` | I | — | — | RT AU | V · C · `customer_events` |
| `customer.note_added` | add note | `note {id, customer_id, body {text}, author_id}` | I | — | NT: mention | RT | V · C · `customer_events` |
| `customer.note_updated` / `customer.note_deleted` | edit/delete note | `note …` / `note_id` | I | — | — | RT | V · C · `customer_events` |
| `customer.project_linked` | link project to customer | `customer_id, project_id` | I | — | — | RT | A · C · `customer_events` |
| `customer.project_unlinked` | unlink | `customer_id, project_id` | I | — | — | RT | A · C · `customer_events` |
| `customer_request.created` | capture request (email, call note, Slack, API, portal) | `request {id, customer_id, contact_id?, issue_id?, body {text}, source enum(email,call,slack,api,manual,portal), created_by}` | I | CustomerRequest/create | — | RT AN | V · C · `customer_events` |
| `customer_request.updated` | edit | `request …` | I | CustomerRequest/update | — | RT | V · C · `customer_events` |
| `customer_request.linked` | link to issue (demand count) | `request_id, issue_id, previous_issue_id?, demand_count int, demand_revenue num?` | I | →CustomerRequest/update | — | RT AN | V · C · `customer_events` |
| `customer_request.unlinked` | unlink | `request_id, issue_id, demand_count int` | I | →CustomerRequest/update | — | RT AN | V · C · `customer_events` |
| `customer_request.deleted` | delete | `request_id` | I | CustomerRequest/remove | — | RT | V · C · `customer_events` |

### 3.14 SLA (`sla`)

Per-issue SLA timers are evaluated against current state (section 1.5); the tick (section 6) emits the time-based events.

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `sla_policy.created` | SLA admin | `policy {id, team_id, name, order int, applicability json, targets [{priority, first_response_s, resolution_s, time_basis enum(business,calendar)}], pause_status_ids, escalations [{pct, actions}], version}` | I | — | — | CI AU | V · W · AL |
| `sla_policy.updated` | edit (versioned; applies to new tickets) | `policy …`, `recalculate_open bool, open_count int` | I | — | — | CI AU | V · W · AL |
| `sla_policy.archived` | archive | `policy_id` | I | — | — | CI AU | V · W · AL |
| `sla_calendar.created` | calendar editor (hours, timezone) | `calendar {id, name, timezone, working_hours json, scope enum(workspace,team,customer,tier)}` | I | — | — | CI AU | V · W · AL |
| `sla_calendar.updated` / `sla_calendar.deleted` | edit/delete | `calendar …` / `calendar_id` | I | — | — | CI AU | V · W · AL |
| `sla_holiday.added` | add or ICS import | `calendar_id, dates date[], source enum(manual,ics,list)` | I | — | — | CI AU | A · W · AL |
| `sla_holiday.removed` | remove | `calendar_id, dates date[]` | I | — | — | CI AU | A · W · AL |
| `issue_sla.set` | ticket matches policy (create, triage accept, type/customer change) | `sla IssueSlaSnap {id, issue_id, kind enum(first_response,resolution,triage), policy_id, policy_version, started_at, due_at, calendar_id}` | I | IssueSLA/set | — | RT AN | V · I · IE |
| `issue_sla.paused` | status with `pauses_sla`, pause label/condition | `sla_id, kind, reason enum(status,label,manual), status_id?, paused_at` | I | — | — | RT AN | V · I · IE |
| `issue_sla.resumed` | leaves pause status, customer reply resumes | `sla_id, kind, paused_total_s int, due_at, previous_due_at` | I | — | — | RT AN | V · I · IE |
| `issue_sla.due_changed` | priority change, policy recalculation, tier/calendar change | `sla_id, kind, due_at, previous_due_at, cause enum(priority,recalc,calendar,tier,override)` | I | — | — | RT | V · I · IE |
| `issue_sla.met` | first staff external reply, or done category reached in time | `sla_id, kind, met_at, elapsed_s int, margin_s int` | I | — | — | RT AN | V · I · IE |
| `issue_sla.at_risk` | tick: `high_risk` threshold (default 75% of target) | `sla_id, kind, due_at, remaining_s int, pct int` | I | IssueSLA/high_risk | NT: sla_warning · RL: sla_warning | RT AN | T · I · IE |
| `issue_sla.escalation_triggered` | tick: escalation step (50/75/100 %, breach + N) | `sla_id, kind, step_id, pct int, actions [{type, target}]` | I | — | NT: sla_warning · RL: sla_warning (filter step) | AN | T · I · IE |
| `issue_sla.breached` | tick: due time passed | `sla_id, kind, due_at, breached_at, overdue_s int` | I | IssueSLA/breached | NT: sla_breach · RL: sla_breached | RT AN | T · I · IE |
| `issue_sla.stopped` | issue deleted, canceled, SLA stopped by override | `sla_id, kind, reason enum(deleted,canceled,override,policy_detached)` | I | — | — | RT | V · I · IE |
| `issue_sla.overridden` | agent/lead extends, stops or resets (`sla.override`, reason required) | `sla_id, action enum(extend,stop,reset), extend_s int?, reason str` | I | — | NT: system_notice (assignee, lead) | AU AN | V · I · AL |
| `sla_policy.recalculation_requested` | "recalculate open tickets" with preview count | `policy_id, open_count int, job_id` | I | — | — | job | N · J · AL |

`IssueSlaSnap` is the `IssueSLA` webhook `data`: `id, issue_id, issue_identifier, kind, policy_id, started_at, due_at, paused bool, breached_at?`.

### 3.15 CSAT, email, canned response, macro, intake (`desk`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `csat_survey.scheduled` | ticket reaches Resolved with CSAT on (delay setting) | `survey {id, issue_id, contact_id, send_at, channels enum(email,in_ticket)}` | I | — | — | — | N · I · `csat` |
| `csat_survey.sent` | send timer; email link and in-ticket prompt | `survey_id, issue_id, contact_id, channels str[]` | C:P-CSAT | — | NT: ticket_survey (customer) | AN | T · I · `csat` |
| `csat_survey.skipped` | disabled, opt-out, recently surveyed, reopened | `survey_id, reason enum(disabled,opted_out,recent,reopened)` | I | — | — | AN | N · I · `csat` |
| `csat_response.submitted` | customer submits stars and comment | `response {survey_id, issue_id, customer_id, contact_id, score int(1-5), comment {text}?, agent_ids uuid[]}` | C:P-CSAT (own response) | — | NT: system_notice (lead, low score ≤ 2, +) | AN | V · I · `csat` |
| `csat_survey.expired` | no response after N days | `survey_id` | I | — | — | AN | T · I · `csat` |
| `email_message.received` | SES inbound (`email-in`) or IMAP poll | `message {id, direction enum(inbound), message_id str, in_reply_to?, references str[], from, to str[], cc str[], subject, raw_key, size_bytes int, attachment_count int, via enum(ses,imap), spf, dkim, auto_submitted bool}` | I | — | — | AN | X · N · `email_messages` |
| `email_message.matched` | thread match by headers or `[DQ-123]` token, or new ticket | `message_id, issue_id?, match_by enum(header,subject_token,new_ticket,sender_domain), comment_id?` | I | — | — | AN | X · I · `email_messages` |
| `email_message.rejected` | auto-reply/loop/rate limit/spam/unknown address/too large/suppressed | `message_id, reason enum(auto_reply,loop,rate_limited,spam,unknown_address,too_large,suppressed)` | I | — | — | AN | X · N · `email_messages` |
| `email_message.queued` | outbound email requested (notification, template, reply) | `message {id, issue_id?, notification_id?, template_key, to str[], language}` | I | — | — | — | N · N · `email_messages` |
| `email_message.sent` | provider accepted | `message_id, provider enum(ses,smtp,sendgrid,mailgun), provider_message_id` | I | — | — | AN | N · N · `email_messages` |
| `email_message.bounced` | SES/provider bounce | `message_id, recipient, kind enum(hard,soft), diagnostic?` | I | — | NT: system_notice (sender, admins on hard bounce) | AN | X · N · `email_messages` |
| `email_message.complained` | spam complaint | `message_id, recipient` | I | — | NT: system_notice (admins) | AN | X · N · `email_messages` |
| `email_message.failed` | send error after retries | `message_id, error_code, attempts int` | I | — | NT: system_notice (admins) | AN | N · N · `email_messages` |
| `email_suppression.added` | hard bounce, complaint, manual | `address, reason enum(bounce,complaint,manual)` | I | — | — | AU | V · W · `email_suppressions` |
| `email_suppression.removed` | admin removes | `address` | I | — | — | AU | V · W · `email_suppressions` |
| `email_address.created` | support address mapping (team, type, template) | `address {id, email, team_id, issue_type_id?, template_id?, via enum(ses,imap)}` | I | — | — | CI AU | V · W · AL |
| `email_address.updated` / `email_address.deleted` | edit/delete | `address …` / `address_id` | I | — | — | CI AU | V · W · AL |
| `email_domain.verification_changed` | DNS verification (SPF/DKIM/DMARC) polling | `domain, status enum(pending,verified,failed), records json` | I | — | NT: system_notice (admin on change) | AU | N · W · AL |
| `email_template.updated` | template per event/language | `template {key, language, version}` | I | — | — | AU | V · W · AL |
| `canned_response.created` | library editor, personal | `canned {id, scope enum(shared,personal), category, language, title, owner_id}` | I | — | — | — | V · W · AL |
| `canned_response.updated` / `canned_response.deleted` | edit/delete | `canned …` / `canned_id` | I | — | — | — | V · W · AL |
| `canned_response.used` | inserted in composer | `canned_id, issue_id, comment_id?` | I | — | — | AN | N · N · analytics only |
| `macro.created` | macro editor | `macro {id, name, scope enum(shared,personal), owner_id, actions json}` | I | — | — | AU | V · W · AL |
| `macro.updated` / `macro.deleted` | edit/delete | `macro …` / `macro_id` | I | — | — | AU | V · W · AL |
| `macro.executed` | run macro on ticket (reply plus field changes plus status) | `macro_id, issue_id, actions_applied [{type, result}], comment_id?` | I | — | — | AN | N · I · IE |
| `intake_source.created` | Slack/web form/email/API intake config | `source {id, kind enum(email,slack,teams,form,api), team_id, issue_type_id?, template_id?}` | I | — | — | AU | V · W · AL |
| `intake_source.updated` / `intake_source.deleted` | edit/delete | `source …` / `source_id` | I | — | — | AU | V · W · AL |

### 3.16 Notification, reminder, push (`notify`)

All notification rows are user-private (`scope.user_id` set, `visibility = internal` for staff; customer-notification rows are `customer`).

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `notification.created` | `notifications` consumer for a source event | `notification {id, user_id, type, issue_id?, project_id?, customer_id?, actor {type, id}, summary_key, params json, group_key, source_event_id, channels_planned str[], is_locked bool}` | C:P-NOTIF (own, customer notification types) | — | — | RT (user channel) channel dispatchers AN | `notif:{user_id}:{source_event_id}:{type}` · U · `notifications` (read: 60 d) |
| `notification.read` | open row, `U`, preview opened | `notification_ids uuid[], via enum(open,key,preview)` | I | — | — | RT (user channel) | N · U · OB |
| `notification.unread` | `U` toggle | `notification_ids uuid[]` | I | — | — | RT (user channel) | N · U · OB |
| `notification.all_read` | `Alt+U` mark all read | `count int, before ts` | I | — | — | RT (user channel) | N · U · OB |
| `notification.snoozed` | `H` snooze | `notification_id, until ts` | I | — | — | RT (user channel) | N · U · OB |
| `notification.unsnoozed` | snooze timer | `notification_id` | I | — | — | RT (user channel) | T · U · OB |
| `notification.archived` | `Backspace` | `notification_ids uuid[]` | I | — | — | RT (user channel) | N · U · OB |
| `notification.deleted` | `Shift+Backspace` delete read, retraction, retention purge | `notification_ids uuid[], reason enum(user,retracted,retention)` | I | — | — | RT (user channel) | N · U · OB |
| `notification.dispatched` | channel dispatcher result | `notification_id, channel enum(inbox,email,slack,teams,push), status enum(sent,suppressed_by_pref,suppressed_quiet_hours,failed), provider_ref?` | I | — | — | AN | `{notification_id}:{channel}` · U · `notifications` |
| `notification.digest_sent` | digest timer | `user_id, window enum(daily,weekly), count int, channel` | I | — | — | AN | T · U · OB |
| `notification_prefs.updated` | user prefs matrix, quiet hours, digest | `user_id, changes [{channel, type, enabled}], set_by enum(user,admin), locked_by_admin bool` | I | — | — | CI RT (user channel) AU (admin set) | V · U · AL (admin) / OB |
| `notification_default.updated` | workspace/team defaults, locks (e.g. SLA breach mandatory) | `scope enum(workspace,team), scope_id?, changes [{type, channel, enabled, locked bool}]` | I | — | — | CI AU | V · W · AL |
| `reminder.set` | `H` on an issue | `reminder {id, user_id, issue_id, remind_at}` | I | — | — | — | V · U · `reminders` |
| `reminder.due` | reminder timer | `reminder_id, issue_id` | I | — | NT: reminder (+) | — | T · U · `reminders` |
| `reminder.canceled` | cancel/complete | `reminder_id` | I | — | — | — | V · U · `reminders` |
| `push_subscription.registered` | enable web push (VAPID) on a device | `subscription {id, user_id, device_label, platform}` (endpoint/keys never in event) | I | — | — | — | V · U · `push_subscriptions` |
| `push_subscription.revoked` | revoke device, 410 from push service | `subscription_id, reason enum(user,gone)` | I | — | — | — | V · U · `push_subscriptions` |

### 3.17 Rule, rule run, delay, incoming webhook, gate registry (`rules`)

Rule configuration changes use draft/publish: only publish-level events exist. Rules never trigger on events of this section (`RL: —`, section 1.6).

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `rule.created` | create rule (also channel routing page, template, import) | `rule {id, name, kind enum(rule,channel_route), owner_id, scope {kind enum(workspace,teams,issue_types,projects), ids}, trigger str, order int, run_as {kind enum(system,owner,role), role_id?}, allowed_group_ids, enabled bool}` | I | — | — | AU | V · W · AL |
| `rule.updated` | metadata edit (name, owner, scope, order, stop flag) | `rule …` · changed fields | I | — | NT: rule_notice (owner, when changed by someone else) | AU | V · W · AL |
| `rule.published` | publish draft (version) | `rule_id, version int, diff_summary {steps_added, steps_removed, steps_changed}` | I | — | — | AU CI | V · W · AL |
| `rule.version_restored` | restore published version | `rule_id, version int, restored_from int` | I | — | — | AU CI | V · W · AL |
| `rule.enabled` / `rule.disabled` | toggle | `rule_id, by enum(user,system)` | I | — | — | AU CI | V · W · AL |
| `rule.auto_disabled` | N consecutive failures (default 10) | `rule_id, consecutive_failures int, last_error str` | I | — | NT: rule_notice (owner) | AU CI | V · W · AL |
| `rule.invalidated` | referenced field/status/label deleted or permission lost | `rule_id, reason enum(field_deleted,status_deleted,label_deleted,permission_lost,owner_removed), refs str[]` | I | — | NT: rule_notice (owner) | CI | N · W · AL |
| `rule.reordered` | drag order, stop-processing flag | `trigger str, order uuid[]` | I | — | — | AU CI | N · W · AL |
| `rule.deleted` | delete | `rule_id` | I | — | — | AU CI | V · W · AL |
| `rule.imported` | import rule JSON / template instantiate | `rule_ids uuid[], source enum(json,template)` | I | — | — | AU | N · W · AL |
| `rule_run.completed` | run finished (matched or not), including `run once for real` | `run RuleRunSnap {id, rule_id, rule_version, trigger_event_id, trigger_type, chain_id, depth, matched bool, conditions [{expr, result}], actions [{type, target, before json, after json, status enum(ok,failed,skipped)}], status enum(success,partial,no_match), duration_ms int, dry_run bool}` | I | RuleRun/create | NT: rule_notice (owner, only when action `notify` fires or partial) | AN | `run:{rule_id}:{trigger_event_id}` · E · `rule_runs` (90 d) |
| `rule_run.failed` | action error, permission lost, missing reference | `run RuleRunSnap, error {code, message}, failed_step int` | I | RuleRun/create | NT: rule_notice (owner) | AN | `run:{rule_id}:{trigger_event_id}` · E · `rule_runs` (90 d) |
| `rule_run.skipped` | loop guard, limit, origin | `rule_id, trigger_event_id, reason enum(depth,reentry,origin,disabled,limit_throttled,cascade_cycle), chain_id, depth` | I | — | — | AN | `run:{rule_id}:{trigger_event_id}` · E · `rule_runs` (90 d) |
| `rule_run.dry_run_completed` | Test run on sample issue or last N events (no side effects) | `rule_id, sample {issue_id?, event_ids}, results [...]` | I | — | — | — | N · E · `rule_runs` (30 d) |
| `rule_schedule.fired` | rule `schedule` trigger (cron/relative) due | `rule_id, fire_at ts, window {from, to}, match_count int` | I | — | — | — | T · E · OB |
| `rule_delay.scheduled` | DELAY step reached | `delay {id, rule_id, run_id, issue_id, resume_at, step_index int, max_days int}` | I | — | — | — | V · E · `rule_delays` |
| `rule_delay.fired` | resume timer; condition re-checked | `delay_id, rule_id, issue_id, condition_still_true bool` | I | — | — | — | T · E · `rule_delays` |
| `rule_delay.canceled` | condition no longer holds, rule disabled/changed, issue deleted, manual | `delay_id, reason enum(condition_false,rule_disabled,rule_changed,issue_deleted,manual,expired)` | I | — | — | — | V · E · `rule_delays` |
| `rule_endpoint.created` | incoming webhook endpoint for a rule | `endpoint {rule_id, secret_hint, ip_allow_list_count int}` | I | — | — | AU | V · E · AL |
| `rule_endpoint.secret_rotated` | rotate secret | `rule_id` | I | — | — | AU | N · E · AL |
| `rule_endpoint.deleted` | remove | `rule_id` | I | — | — | AU | N · E · AL |
| `webhook_in.received` | `POST /v1/webhooks/in/{rule_id}` | `rule_id, webhook_id str (Webhook-Id), status enum(accepted,duplicate,rejected_signature,rejected_ip,rate_limited,invalid_payload), payload_ref, mapped json` | I | — | — | AN | `webhook_in:{rule_id}:{webhook_id}` · E · `webhook_in_log` (30 d) |

### 3.18 Outbound webhook and delivery (`webhooks`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `webhook.created` | Webhooks admin | `webhook {id, label, url_host, resource_types str[], team_id?, all_public_teams bool, include_internal bool, enabled bool}` | I | — | — | AU | V · W · AL |
| `webhook.updated` | edit | `webhook …` · changed fields | I | — | — | AU | V · W · AL |
| `webhook.deleted` | delete | `webhook_id` | I | — | — | AU | V · W · AL |
| `webhook.secret_rotated` | reveal-once / rotate | `webhook_id` | I | — | — | AU | N · W · AL |
| `webhook.internal_access_changed` | `include_internal` opt-in toggled (`webhook.internal.enable`) | `webhook_id, include_internal bool, previous bool, acknowledged_warning bool` | I | — | NT: system_notice (admins) | AU SIEM | V · W · AL |
| `webhook.enabled` / `webhook.disabled` | manual toggle or re-enable | `webhook_id, by enum(user,system)` | I | — | — | AU | V · W · AL |
| `webhook.auto_disabled` | repeated delivery failure | `webhook_id, consecutive_failures int, last_status int?` | I | — | NT: system_notice (admins, creator) | AU | V · W · AL |
| `webhook.test_sent` | "Test event" button | `webhook_id, delivery_id, status_code int?` | I | — | — | — | N · W · `webhook_deliveries` |
| `webhook_delivery.succeeded` | 2xx within 5 s | `delivery {id, webhook_id, event_id, resource_type, action, attempt int, status_code int, latency_ms int}` | I | — | — | — | `delivery:{id}:{attempt}` · E · `webhook_deliveries` (90 d, fixed class M) |
| `webhook_delivery.failed` | non-2xx, timeout; schedules next attempt (1 min, 1 h, 6 h) | `delivery …, error str, next_attempt_at ts?` | I | — | — | — | `delivery:{id}:{attempt}` · E · `webhook_deliveries` |
| `webhook_delivery.dead` | all attempts exhausted | `delivery …, attempts int` | I | — | NT: system_notice (admins) | AN | `delivery:{id}:dead` · E · `webhook_deliveries` |
| `webhook_delivery.redelivered` | "Redeliver" button | `delivery_id, new_delivery_id, by` | I | — | — | AU | N · E · `webhook_deliveries` |

`webhook_delivery.succeeded/failed` are written straight to `webhook_deliveries` (high volume) and are **not** outbox events; `dead`, `webhook.auto_disabled` and the admin ones are.

### 3.19 Integration, git, chat, channel routing (`integrations`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `integration.connected` | OAuth connect or token (credentials never in event) | `integration {id, provider enum(github,gitlab,bitbucket,slack,teams,ses,imap,smtp,sendgrid,mailgun,linear,jira), scope enum(workspace,team), team_ids, base_url_host?}` | I | — | — | AU | V · W · AL |
| `integration.updated` | edit config, repo mapping | `integration …` | I | — | — | AU | V · W · AL |
| `integration.credentials_rotated` | rotate | `integration_id` | I | — | — | AU | N · W · AL |
| `integration.status_changed` | health check, auth error, recovery | `integration_id, from, to enum(connected,degraded,error), error_code?` | I | — | NT: system_notice (admins) | RT | V · W · `integrations_health` |
| `integration.disconnected` | disconnect | `integration_id` | I | — | — | AU | V · W · AL |
| `integration_event.received` | any inbound provider event verified (git, Slack, Teams) | `integration_id, provider, event_type, delivery_id, verified bool` | I | — | — | — | X · N · `integration_event_log` (14 d) |
| `git_repo.linked` | link repo to team, branch format | `repo {id, integration_id, provider, full_name, team_id, default_branch, branch_format}` | I | — | — | AU | V · T · AL |
| `git_repo.unlinked` | unlink | `repo_id` | I | — | — | AU | V · T · AL |
| `git_link.created` | key found in branch/PR/commit, manual link, Create-branch button | `link {id, issue_id, provider, kind enum(branch,pr,commit), external_id, url, title, state, matched_by enum(branch_name,title,description,commit_message,manual,create_branch)}` | I | Attachment/create (kind git) | RL: issue_updated | RT | X · I · IE |
| `git_link.updated` | PR state/title/check change | `link …` · `{state, title, checks}` | I | Attachment/update | — | RT | X · I · IE |
| `git_link.removed` | unlink or closed branch removed | `link_id, issue_id` | I | Attachment/remove | — | RT | X · I · IE |
| `git_branch.created` | "Create branch" on issue (provider API) | `issue_id, repo_id, branch_name, from_branch` | I | — | — | — | X · I · IE |
| `git_commit.pushed` | push containing a key | `issue_ids uuid[], repo_id, branch, commits [{sha, message_excerpt, author_login}]` | I | — | — | AN | X · N · `integration_event_log` |
| `git_pr.opened` | PR/MR opened | `pr GitPr {link_id?, provider, repo_id, number int, url, title, author_login, author_user_id?, head_branch, base_branch, state enum(open,draft), checks enum(none,pending,success,failure)}`, `issue_ids uuid[]` | I | — | RL: git_pr_event (pr_event=opened) | AN | X · I · IE |
| `git_pr.ready_for_review` | draft to ready | `pr GitPr, issue_ids` | I | — | RL: git_pr_event | — | X · I · IE |
| `git_pr.review_submitted` | review approved/changes requested | `pr GitPr, issue_ids, review enum(approved,changes_requested,commented), reviewer_login` | I | — | RL: git_pr_event | — | X · I · IE |
| `git_pr.checks_changed` | CI/pipeline result | `pr GitPr, issue_ids, checks enum(pending,success,failure)` | I | — | RL: git_pr_event | — | X · I · IE |
| `git_pr.merged` | merged | `pr GitPr, issue_ids, merged_at ts, merged_by_login` | I | — | RL: git_pr_event (gate `pr_merged` becomes satisfiable) | AN | X · I · IE |
| `git_pr.closed` | closed without merge | `pr GitPr, issue_ids` | I | — | RL: git_pr_event | — | X · I · IE |
| `git_pr.reopened` | reopened | `pr GitPr, issue_ids` | I | — | RL: git_pr_event | — | X · I · IE |
| `chat_command.received` | Slack/Teams slash command (create, search, assign) | `provider, command, user_ref {external_id, user_id?}, issue_id?, channel_id` | I | — | — | AN | X · N · `integration_event_log` |
| `chat_message_action.received` | "Create issue from message" | `provider, channel_id, message_ts, user_ref, issue_id?` | I | — | — | AN | X · N · `integration_event_log` |
| `chat_thread.linked` | thread to issue sync (internal or external comments per mapping) | `issue_id, provider, channel_id, thread_ts, sync_internal bool` | I | — | — | AU | A · I · IE |
| `chat_thread.unlinked` | unlink | `issue_id, provider, thread_ts` | I | — | — | AU | A · I · IE |
| `external_account.linked` | per-user account linking (Slack/Teams DMs and "create as me", Git provider identity) | `user_id, provider enum(slack,teams,github,gitlab,bitbucket)` | I | — | — | AU | A · U · AL |
| `external_account.unlinked` | unlink | `user_id, provider` | I | — | — | AU | A · U · AL |
| `channel_route.created` | Channel routing page (rule of kind `channel_route`) | `route {rule_id, scope, text_conditions [{field enum(title,description), op enum(contains,not_contains,starts_with), terms str[]}], combine enum(all,any), targets [{provider, channel_id, audience enum(internal,external)}], template_key, thread_per_issue bool}` | I | — | — | AU | V · W · AL |
| `channel_route.updated` / `channel_route.deleted` | edit/delete | `route …` / `rule_id` | I | — | — | AU | V · W · AL |
| `chat_message.posted` | route or rule posted to Slack/Teams | `provider, channel_id, message_ts, rule_id, issue_id, audience enum(internal,external)` | I | — | — | AN | `chat:{rule_id}:{issue_id}` · I · `integration_event_log` |
| `chat_message.failed` | post failed | `provider, channel_id, rule_id, error_code` | I | — | NT: rule_notice (owner) | — | `chat:{rule_id}:{issue_id}:{n}` · I · `integration_event_log` |

### 3.20 Import, sync, export (`importer`, `syncer`, `exporter`)

Items created by an import or sync are ordinary entity events with `origin.type = import|sync`, `origin.ref_id = job/connector id` and `suppress` set per job (D-evt-5).

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `import_job.created` | wizard step 6 / CLI | `job {id, source enum(linear,jira,github_issues,csv), path enum(public_api,private_fast), dry_run bool, incremental_of_job_id?, scope json, mapping_preset_id?, created_by}` | I | — | — | AU | V · J · AL |
| `import_job.started` | worker picks up | `job_id` | I | — | — | RT (job channel) | N · J · `import_jobs` |
| `import_job.progress` | throttled tick (not outbox) | `job_id, entity str, done int, total int, rate num` | I | — | — | RT (job channel) only | n/a · J · ephemeral |
| `import_job.paused` / `import_job.resumed` | pause/resume | `job_id` | I | — | — | RT (job channel) | N · J · `import_jobs` |
| `import_job.dry_run_completed` | dry run | `job_id, counts json, warnings int, report_file_id` | I | — | NT: system_notice (starter) | AU | N · J · `import_jobs` |
| `import_job.completed` | finished | `job_id, counts {created, updated, skipped, failed}, duration_s int, bypass_gates bool, migrated_label_applied bool` | I | — | NT: system_notice (import finished) | AU AN | N · J · `import_jobs` |
| `import_job.failed` | fatal error | `job_id, error_code, partial_counts json` | I | — | NT: system_notice | AU | N · J · `import_jobs` |
| `import_job.canceled` | cancel | `job_id` | I | — | — | AU | N · J · `import_jobs` |
| `import_job.rollback_started` | rollback (confirmed, impact count) | `job_id, to_delete_count int, blocked_edited_count int, forced bool` | I | — | — | AU | N · J · AL |
| `import_job.rollback_completed` | rollback done | `job_id, deleted int, blocked int` | I | — | NT: system_notice | AU | N · J · AL |
| `import_mapping_preset.saved` | save mapping preset | `preset {id, name, source}` | I | — | — | — | V · W · `import_presets` |
| `sync_connector.created` | connector wizard (Linear/Jira) | `connector {id, system enum(linear,jira), direction enum(in,out,two_way), team_ids, field_sets [{fields, owner enum(draqen,source,both)}], conflict_policy enum(last_writer,source,draqen,manual)}` | I | — | — | AU | V · W · AL |
| `sync_connector.updated` | edit mapping/policy | `connector …` | I | — | — | AU | V · W · AL |
| `sync_connector.paused` / `sync_connector.resumed` | pause/resume | `connector_id` | I | — | — | AU | V · W · AL |
| `sync_connector.disabled` | safe disable | `connector_id, unlinked_count int` | I | — | — | AU | V · W · AL |
| `sync_connector.deleted` | delete | `connector_id` | I | — | — | AU | V · W · AL |
| `sync_event.received` | external webhook or polling fallback | `connector_id, external_type, external_id, received_via enum(webhook,poll), delivery_id` | I | — | — | — | X · N · `sync_log` (30 d) |
| `sync_item.synced` | an item written in either direction (high volume) | `connector_id, entity_type, entity_id, external_id, direction enum(in,out), fields str[], result enum(created,updated,noop)` | I | — | — | AN | `sync:{connector_id}:{entity_id}:{version}` · E · `sync_log` |
| `sync_item.unlinked` | "unlink" action; Migrated label removed | `connector_id, entity_type, entity_id, external_id` | I | — | — | AU | A · E · `sync_log` |
| `sync_conflict.detected` | both sides changed owned field | `connector_id, entity_id, field, policy, resolution enum(local,remote,queued)` | I | — | NT: system_notice (connector owner, when queued) | AN | V · E · `sync_log` |
| `sync_conflict.resolved` | manual review queue resolved | `connector_id, entity_id, field, resolution enum(local,remote), by` | I | — | — | AU | V · E · `sync_log` |
| `sync_error.queued` | write failed | `connector_id, entity_id, error_code, attempts int` | I | — | — | — | X · E · `sync_log` |
| `sync_error.retried` / `sync_error.skipped` | retry/skip from health dashboard | `connector_id, error_id` | I | — | — | AU | N · E · `sync_log` |
| `sync_connector.lag_alert` | lag above threshold (timer) | `connector_id, lag_s int, threshold_s int` | I | — | NT: system_notice (owner) | — | T · W · `sync_log` |
| `sync_connector.drift_detected` | mapping drift (deleted status, new field) | `connector_id, drift [{kind, ref}]` | I | — | NT: system_notice (owner) | — | T · W · `sync_log` |
| `export_job.requested` | workspace export, view export, compat CSV, scheduled | `job {id, kind enum(workspace,view,scheduled,linear_csv,jira_csv), format enum(json,csv,xlsx,zip), view_id?, redact_customer_data bool, schedule_id?, requested_by}` | I | — | — | AU (workspace) | V · J · AL |
| `export_job.started` | worker starts | `job_id` | I | — | — | RT (job channel) | N · J · `export_jobs` |
| `export_job.completed` | file ready | `job_id, file_id, size_bytes int, expires_at ts` | I | — | NT: system_notice (export ready) | AU | N · J · `export_jobs` |
| `export_job.failed` | error, size cap | `job_id, error_code` | I | — | NT: system_notice | — | N · J · `export_jobs` |
| `export_job.downloaded` | file downloaded via `GET /v1/exports/{id}` | `job_id, ip_hash` | I | — | — | AU | N · J · AL |
| `export_job.expired` | expiry timer purges file | `job_id, file_id` | I | — | — | — | T · J · `export_jobs` |
| `export_schedule.created` | scheduled export to S3/email (recipient allow-list) | `schedule {id, cron, kind, destination enum(s3,email), recipient_count int}` | I | — | — | AU | V · W · AL |
| `export_schedule.updated` / `export_schedule.deleted` | edit/delete | `schedule …` | I | — | — | AU | V · W · AL |

### 3.21 Identity: member, invitation, group, role, assignment, access request, elevation, view-as, auth (`identity`)

All rows in this section write `AU` unless stated; `Store AL`.

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `invitation.created` | invite by email, CSV bulk, customer admin invites | `invitation {id, email, member_type enum(internal,customer,guest), role_ids, team_ids, customer_id?, expires_at, guest_expires_at?, invited_by}` | I | — | — | email via `email_message.queued` | V · W · AL |
| `invitation.bulk_created` | CSV bulk invite | `batch_id, count int, member_type` | I | — | — | — | N · J · AL |
| `invitation.resent` | resend | `invitation_id` | I | — | — | — | N · W · AL |
| `invitation.revoked` | revoke | `invitation_id` | I | — | — | — | V · W · AL |
| `invitation.accepted` | invitee signs in | `invitation_id, user_id` | I | — | — | triggers `member.joined` | V · W · AL |
| `invitation.expired` | expiry timer | `invitation_id` | I | — | — | — | T · W · AL |
| `member.joined` | invitation accepted, domain auto-join, SSO JIT, SCIM, placeholder claimed | `member {user_id, member_type, role_ids, team_ids, customer_id?, source enum(invitation,auto_join,sso_jit,scim,placeholder_claimed,customer_invite)}` | I | User/create, Member/create | — | RT billing (seat count) | V · W · AL |
| `member.profile_updated` | edit profile (name, avatar, role titles) | `user {id, name, display_name, avatar_url, role_titles str[]}` · changed fields | I (email never to customers) | User/update | — | RT | V · W · AL |
| `member.role_changed` | convenience summary of assignment changes | `user_id, before_role_ids, after_role_ids` | I | Member/update | NT: system_notice (member, when raised/lowered, optional) | CI RT | V · W · AL |
| `member.suspended` | suspend | `user_id, reason?` | I | Member/update | — | CI RT billing | V · W · AL |
| `member.unsuspended` | unsuspend | `user_id` | I | Member/update | — | CI RT billing | V · W · AL |
| `member.removed` | remove, with reassign choice | `user_id, reassigned_to?, reassigned_count int` | I | Member/remove, User/update | — | CI RT billing | V · W · AL |
| `member.ownership_transferred` | owner transfer (last-owner protection) | `from_user_id, to_user_id` | I | Member/update | NT: system_notice (both) | CI | N · W · AL |
| `member.placeholder_created` | importer unmapped user | `placeholder_user_id, job_id, external_id, email?` | I | — | — | (not a seat) | A · J · AL |
| `member.placeholder_claimed` | first login matches placeholder | `placeholder_user_id, user_id` | I | Member/create | — | billing | A · W · AL |
| `member.guest_expiring` | guest expiry timer (7 days before) | `user_id, expires_at` | I | — | NT: system_notice (inviter, admins) | — | T · W · AL |
| `member.guest_expired` | guest expiry timer | `user_id` | I | Member/update | — | CI | T · W · AL |
| `group.created` / `group.updated` / `group.deleted` | Groups page | `group {id, name, source enum(manual,scim)}` | I | — | — | CI | V · W · AL |
| `group.member_added` / `group.member_removed` | edit group | `group_id, user_id` | I | — | — | CI | A · W · AL |
| `role.created` | create/clone/import role | `role {id, name, member_type, system bool, version}` | I | — | — | — | V · W · AL |
| `role.updated` | metadata edit | `role …` | I | — | — | — | V · W · AL |
| `role.published` | publish draft (permission matrix, scoped overrides) | `role_id, version int, diff {atoms_added int, atoms_removed int, denies_changed int, overrides_changed int}, impacted_user_count int` | I | — | — | CI RT AU SIEM | V · W · AL |
| `role.version_restored` | restore version | `role_id, version, restored_from` | I | — | — | CI AU | V · W · AL |
| `role.deleted` | delete (non-protected) | `role_id, reassigned_to_role_id?` | I | — | — | CI AU | V · W · AL |
| `role_assignment.created` | assign role at scope (workspace/team/project/issue type/transition/field/customer/label), invitation, group | `assignment {id, principal_type enum(user,group), principal_id, role_id, scope_type, scope_id?, expires_at?, source enum(manual,invitation,elevation,group,blueprint,scim)}` | I | — | NT: system_notice (assignee, optional) | CI RT | V · W · AL |
| `role_assignment.updated` | change expiry/scope | `assignment …` | I | — | — | CI | V · W · AL |
| `role_assignment.revoked` | revoke | `assignment_id, reason enum(manual,member_removed,elevation_end)` | I | — | — | CI | V · W · AL |
| `role_assignment.expired` | expiry timer | `assignment_id` | I | — | — | CI | T · W · AL |
| `access_request.created` | user hits a forbidden page and requests access (internal members only) | `request {id, user_id, resource_type, resource_id, permission_atom, reason str, routed_to_user_ids}` | I | — | NT: access_request (+) → team owners, admins | RT | V · W · AL |
| `access_request.approved` | approver picks role and optional expiry | `request_id, role_id, expires_at?, decided_by` | I | — | NT: access_request (+) → requester | CI RT | V · W · AL |
| `access_request.denied` | deny | `request_id, decided_by, reason?` | I | — | NT: access_request (+) → requester | RT | V · W · AL |
| `access_request.canceled` | requester cancels | `request_id` | I | — | — | RT | V · W · AL |
| `access_request.expired` | no decision after N days (policy) | `request_id` | I | — | NT: access_request (+) → requester | — | T · W · AL |
| `elevation.granted` | time-boxed elevation with reason (max 24 h default) | `elevation {id, user_id, role_id, reason str, granted_until ts, max_duration_s int}` | I | — | NT: system_notice (admins) | CI SIEM | V · W · AL |
| `elevation.reverted` | expiry timer or early revoke | `elevation_id, cause enum(expired,revoked)` | I | — | NT: system_notice (admins) | CI | T · W · AL |
| `view_as.started` | admin "View as" user/role/customer (read-only) | `target {user_id?, role_id?, customer_mode bool}, token_ttl_s int` | I | — | — | SIEM | N · W · AL |
| `view_as.ended` | end/expire | `session_id, writes_blocked int` | I | — | — | SIEM | N · W · AL |
| `access_review.generated` | scheduled access review report | `review {id, period, counts {users, inactive, guests_expiring, elevated, overrides}}` | I | — | NT: system_notice (reviewers) | — | T · W · AL |
| `access_review.signed_off` | reviewer sign-off | `review_id, reviewer_id, notes?` | I | — | — | — | V · W · AL |
| `authz.invalidated` | role/assignment/group/member/customer change (cache invalidation, takes effect in seconds) | `reason str, scopes enum(workspace,team,user,customer)[], user_ids uuid[]?` | I | — | — | CI RT (sys channel) | N · W · OB |
| `auth_realm.created` / `auth_realm.updated` / `auth_realm.deleted` | Auth realms page | `realm {id, member_type, provider, enforce_2fa bool, enforce_sso bool}` (config secrets never in event) | I | — | — | AU | V · W · AL |
| `auth_realm.tested` | test login | `realm_id, result enum(ok,failed)` | I | — | — | — | N · W · AL |
| `security_policy.updated` | security policy page (2FA, providers, IP allow-list, session age, guests, API key policy, webhook policy, upload limit) | `changes [{key, old, new}]` | I | — | NT: system_notice (admins) | CI AU SIEM | V · W · AL |
| `auth.sign_in_succeeded` | sign-in via realm (host/Firebase/SSO) | `user_id, realm_id, provider, ip_hash, ua_hash, method` | I | — | — | SIEM | N · U · AL |
| `auth.sign_in_failed` | failed attempt | `identifier_hash, realm_id, provider, reason, ip_hash` | I | — | — | SIEM | N · N · AL |
| `auth.two_factor_changed` | 2FA enrolled/removed | `user_id, enabled bool` | I | — | NT: system_notice (user) | SIEM | N · U · AL |
| `auth.session_revoked` | sign out everywhere, revoke device | `user_id, session_id?, all bool, by` | I | — | — | SIEM | N · U · AL |
| `auth.ip_blocked` | IP allow-list rejection | `ip_hash, rule` | I | — | — | SIEM | N · N · AL |
| `api_key.created` | personal or workspace key (shown once) | `key {id, kind enum(personal,workspace,mcp), owner_user_id?, app_user_id?, scopes str[], team_ids, expires_at?, prefix}` | I | — | — | SIEM | V · W · AL |
| `api_key.rotated` / `api_key.revoked` | rotate/revoke | `key_id` | I | — | NT: system_notice (owner) | SIEM | V · W · AL |
| `api_key.expiring` | timer (7 days before) | `key_id, expires_at` | I | — | NT: system_notice (owner) | — | T · W · AL |
| `api_key.expired` | timer | `key_id` | I | — | NT: system_notice (owner) | — | T · W · AL |
| `oauth_app.created` / `oauth_app.updated` / `oauth_app.deleted` | OAuth app admin | `app {id, name, redirect_uris, scopes, actor_modes}` | I | — | — | AU | V · W · AL |
| `oauth_app.approved` | admin approves third-party app | `app_id, approved_by` | I | — | — | AU | V · W · AL |
| `oauth_app.revoked` | admin revokes app (all grants) | `app_id, revoked_by, grant_count int` | I | OAuthApp/revoked | — | AU SIEM | V · W · AL |
| `oauth_grant.authorized` | user authorises an app (actor mode app or user) | `grant {id, app_id, user_id, scopes, actor_mode enum(app,user)}` | I | — | — | AU | V · W · AL |
| `oauth_grant.revoked` | user revokes grant | `grant_id, app_id` | I | — | — | AU | V · W · AL |
| `app_user.created` / `app_user.deleted` | app user for actor authorization | `app_user {id, app_id, name}` | I | — | — | AU | V · W · AL |
| `mcp.settings_changed` | MCP enable, tool allow-list | `enabled bool, tools str[]` | I | — | — | AU | V · W · AL |

### 3.22 Config, workspace settings, blueprint, branding, glossary, translation (`workflow`, `platform`, `translation`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `config_version.published` | publish draft of workflow, fields, roles, rules | `version {id, kind enum(workflow,fields,roles,rules), scope_type, scope_id?, number int, previous_version_id?, diff_summary {added int, changed int, removed int}, validation_warnings int}` | I | — | NT: system_notice (admins) | CI RT (sys channel) AU | V · W · AL |
| `config_version.restored` | restore previous version | same | I | — | — | CI RT AU | V · W · AL |
| `config_draft.discarded` | discard draft | `kind, scope_type, scope_id?` | I | — | — | AU | N · W · AL |
| `config_export.created` | export config as code | `package_ref, parts str[]` | I | — | — | AU | N · W · AL |
| `config_import.applied` | import config package | `package_ref, applied int, skipped [{ref, reason}]` | I | — | — | CI AU | N · W · AL |
| `setting.updated` | any settings page that saves immediately (comment settings, transition mode, cycle settings, triage, estimates, service desk, defaults, upload limit, CSAT, customer defaults, notification locks excluded) | `key str, scope_type enum(workspace,team,project,instance_default), scope_id?, old json, new json` | I | — | — | CI RT AU (security keys) | V · W · AL |
| `terminology.updated` | rename terms per language | `changes [{term, language, old, new}]` | I | — | — | CI RT AU | V · W · AL |
| `branding.updated` | logo, colours, domain, email templates, footer, legal | `changes [{key, old_hash?, new_hash?}]` | I | — | — | CI RT AU | V · W · AL |
| `workspace_domain.verified` | custom domain DNS/cert result | `domain, status enum(pending,verified,failed)` | I | — | NT: system_notice (admins) | AU | N · W · AL |
| `regional.updated` | languages, timezone, formats, first weekday, business hours | `changes [{key, old, new}]` | I | — | — | CI RT AU | V · W · AL |
| `blueprint.created` | save workspace/team config as blueprint | `blueprint {id, key, name, version, is_builtin bool, parts str[]}` | I | — | — | AU | V · W · AL |
| `blueprint.exported` | export package | `blueprint_id, checksum` | I | — | — | AU | N · W · AL |
| `blueprint.imported` | import file/URL (schema, entitlement, atoms validated) | `blueprint_id, source enum(file,url,registry), signature_valid bool, skipped [{ref, reason}]` | I | — | — | AU | N · W · AL |
| `blueprint.applied` | apply at creation or additive re-apply | `blueprint_id, version, mode enum(creation,additive), selected str[], merge_report_ref` | I | — | NT: system_notice (admin) | CI AU | N · W · AL |
| `blueprint.update_available` | newer version of applied blueprint (timer) | `blueprint_id, current_version, available_version` | I | — | NT: system_notice (admins) | — | T · W · OB |
| `glossary.created` / `glossary.updated` / `glossary.deleted` | glossary admin | `glossary {id, name, scope enum(workspace,team,customer), scope_id?}` | I | — | — | CI AU | V · W · AL |
| `glossary_entry.created` | add term/sentence | `entry {id, glossary_id, term, match_mode enum(exact,case_insensitive,word,regex), action enum(keep,replace), replacements json}` | I | — | — | CI | V · W · AL |
| `glossary_entry.updated` / `glossary_entry.deleted` | edit/delete | `entry …` / `entry_id` | I | — | — | CI | V · W · AL |
| `glossary_entry.imported` | CSV import | `glossary_id, created int, updated int, conflicts int` | I | — | — | AU | N · J · AL |
| `translation_provider.configured` | add/update provider (Google, AWS, DeepL, LibreTranslate, Bedrock), budget cap | `provider, budget_cap_chars int?, enabled bool` (keys never in event) | I | — | — | AU | V · W · AL |
| `translation_provider.tested` | test button | `provider, result enum(ok,failed)` | I | — | — | — | N · W · AL |
| `translation.completed` | on-demand translate (comment, issue, KB, reply preview) | `target_type enum(comment,issue,kb_article,document,reply_preview), target_id, source_lang, target_lang, provider, chars int, cache_hit bool, glossary_terms_applied int` | I | — | — | AN (usage) | `tr:{target_id}:{target_lang}:{content_hash}` · N · `translation_usage` |
| `translation.failed` | provider error | `target_type, target_id, provider, error_code` | I | — | — | AN | N · N · `translation_usage` |

### 3.23 Plan, usage, workspace, system, jobs (`billing`, `platform`)

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `workspace.created` | workspace creation (host provisioning, blueprint) | `workspace {id, slug, name, blueprint_key, plan_key, deployment_mode enum(per_company,cross_company)}` | I | — | — | AU billing | V · W · AL |
| `workspace.updated` | General page | `workspace …` · changed fields | I | — | — | CI RT AU | V · W · AL |
| `workspace.delete_requested` / `workspace.deleted` | Danger zone | `workspace_id, grace_until?` | I | — | NT: system_notice (owner) | AU | N · W · AL |
| `plan.changed` | plan upgrade/downgrade/licence | `from_plan, to_plan, effective_at, source enum(billing,licence,admin)` | I | — | NT: system_notice (owner) | CI RT AU | V · W · AL |
| `entitlement.changed` | feature flag per plan or override | `feature_key, enabled bool, source` | I | — | — | CI RT | V · W · AL |
| `plan_limit.override_set` | limit above default (cost notice acknowledged) | `limit_key, default json, new json, cost_notice_ack bool` | I | — | NT: system_notice (admins) | AU | V · W · AL |
| `usage.limit_warning` | usage at 80 % and 95 % of plan limit | `resource enum(rule_runs,seats,storage_bytes,translation_chars,api_requests,ai_tokens,exports,webhooks), used num, limit num, pct int, period` | I | — | NT: system_notice (admins) | — | `usage:{resource}:{period}:{pct}` · W · `usage_events` |
| `usage.limit_reached` | limit hit (rules pause, never silent) | `resource, used, limit, behavior enum(paused,blocked,throttled), period` | I | — | NT: system_notice (admins) | AU AN | `usage:{resource}:{period}:100` · W · `usage_events` |
| `usage.limit_cleared` | period rollover or upgrade | `resource, period` | I | — | NT: system_notice (admins) | — | `usage:{resource}:{period}:clear` · W · `usage_events` |
| `license.updated` | on-prem licence file applied | `license {edition, seats int, valid_until}` | I | — | — | AU CI | V · N · AL |
| `license.expiring` | timer (30/7 days) | `valid_until, days_left int` | I | — | NT: system_notice (owner) | — | T · N · OB |
| `instance_setting.updated` | instance admin console (workspace_id null) | `key, old, new` | I | — | — | CI AU | V · N · AL |
| `job.started` | any `worker-jobs` job | `job {id, kind enum(status_replace,field_convert,field_backfill,sla_recalc,visibility_recompute,search_reindex,embedding_backfill,cycle_rollover,bulk_batch,translation_batch,blueprint_apply,release_move,customer_merge,team_archive,label_delete,report_render), requested_by?, params_ref}` | I | — | — | RT (job channel) | N · J · `jobs` |
| `job.progress` | throttled (not outbox) | `job_id, done int, total int` | I | — | — | RT (job channel) only | n/a · J · ephemeral |
| `job.completed` | finished | `job_id, kind, counts json, duration_s int` | I | — | NT: system_notice (requester) | RT AN | N · J · `jobs` (1 yr) |
| `job.failed` | failed after retries | `job_id, kind, error_code, attempts int` | I | — | NT: system_notice (requester, admins) | RT | N · J · `jobs` (1 yr) |
| `retention.purge_completed` | daily retention timer | `scope, counts_by_table json, duration_s int, policy_version` | I | — | — | AU | T · W · AL |
| `retention_policy.updated` | retention page (deleted purge delay, auto-archive, run/webhook/notification retention, export expiry) | `scope enum(workspace,team), scope_id?, changes [{key, old, new}], storage_estimate_bytes int` | I | — | — | AU CI | V · W · AL |
| `audit_anchor.written` | hourly hash anchor to S3 Object Lock | `workspace_id, head_hash, from_seq int, to_seq int, s3_key, lock_until` | I | — | — | — | T · W · AL |
| `audit.verified` | "Verify" button | `result enum(ok,broken), first_broken_seq int?` | I | — | NT: system_notice (admins on broken) | SIEM | N · W · AL |
| `audit.exported` | CSV export from audit page | `filter_hash, rows int` | I | — | — | AU | N · W · AL |
| `audit_sink.created` / `audit_sink.updated` / `audit_sink.deleted` | SIEM sink config (S3, webhook, Splunk HEC, Syslog) | `sink {id, kind, enabled}` (credentials never in event) | I | — | — | AU | V · W · AL |
| `audit_sink.delivery_failed` | sink errors | `sink_id, error_code, backlog int` | I | — | NT: system_notice (admins) | — | T · W · OB |
| `system.partition_maintained` | daily partition job | `tables str[], created int, dropped int` | I | — | — | — | T · N · OB |
| `system.outbox_lag_alert` | relay lag above threshold | `lag_s int, unrelayed int, oldest_id` | I | — | — | alarm | T · N · OB |
| `system.dlq_message_received` | message hit DLQ | `queue, event_id?, job_id?, attempts int, error` | I | — | — | alarm | N · N · OB |
| `system.health_changed` | health prober | `component enum(db,queue,storage,email,realtime), from, to` | I | — | — | alarm | N · N · OB |

### 3.24 Personal and Phase 4 reserved

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `user_prefs.updated` | Preferences (theme, density, language, timezone, behaviour, shell layout, shortcuts, translation, accessibility) | `user_id, keys str[]` (values not in payload) | I | — | — | RT (user channel) | N · U · OB |
| `ai_suggestion.created` | Phase 4: triage, duplicate, reply draft | `suggestion {id, kind enum(triage,duplicate,reply_draft,label), issue_id, payload_ref}` | I | — | — | RT | V · I · IE |
| `ai_suggestion.accepted` / `ai_suggestion.dismissed` | one-click chip | `suggestion_id, by` | I | — | — | AN | N · I · IE |
| `loop_run.started` | Phase 4 loops | `loop_id, trigger_event_id, budget_tokens int` | I | — | — | RT | `loop:{loop_id}:{trigger_event_id}` · E · `loop_runs` |
| `loop_run.completed` / `loop_run.failed` | Phase 4 loops | `loop_id, status, tokens_used int, actions [...]` | I | — | NT: rule_notice (owner) | AN | `loop:{loop_id}:{trigger_event_id}` · E · `loop_runs` |

`issue_drafts` (create modal drafts) intentionally emit **no events** (private, auto-saved every few seconds, 30-day expiry); presence and doc collaboration updates are ephemeral (section 1.8).

---
## 4. Mapping tables

### 4.1 Event to webhook `resource_type` / `action`

Body (12-api section 9): `{ action, type, actor{id,type,name,email,url}, created_at, data, url, updated_from, organization_id, webhook_timestamp, webhook_id }`, headers `Draqen-Delivery|Event|Signature|Timestamp`. `type` is the resource type below. `data` is the entity snapshot rebuilt at delivery time by `internal/eventproj`; `updated_from` is copied from the rollup. `actor.email` is omitted for customer actors unless `include_internal`.

Rules:
1. **Coalescing:** all events of one transaction mapping to the same `(resource_type, entity_id)` become one delivery; action precedence `remove` > `create` > `update`.
2. **Audience classes.** Class A (customer-scoped resources: Issue, Comment, Attachment, Worklog, Reaction, IssueRelation) is projected to the customer-safe shape unless the webhook has `include_internal = true`; internal comments are never sent without it (decided Nov 16). Class B (Project, ProjectUpdate, Document, Cycle, Release, Component, Milestone, Customer, CustomerRequest, IssueLabel, IssueSLA, RuleRun, User, Member, KbArticle, OAuthApp) is internal-by-nature; it is delivered in full to any webhook subscribed to it (creating a webhook is admin-only), except fields that need an extra permission (`customer.financial.read` fields, secrets, emails of customers) which also require `include_internal`. D-evt-14.
3. **Team scope:** a webhook with `team_id` receives events whose `scope.team_id` matches (`Project` matches if any of its `team_ids` matches); an "all public teams" webhook skips private teams.
4. **Suppression:** events with `suppress` containing `webhooks` are skipped. Webhook delivery events are never webhooked.
5. **Remove on loss of audience:** if the subscription's audience is `customer` projection and the entity stops being customer-visible (`issue.visibility_changed` to false, `comment.visibility_changed` to internal, `attachment.visibility_changed` to internal), the delivery is `action=remove`; when it becomes visible, `action=create`.

| Resource type | `create` from | `update` from | `remove` from | Notes |
|---|---|---|---|---|
| `Issue` | `issue.created`, `issue.restored` | `issue.updated` (rollup of every fine-grained issue event, archive/unarchive, move, merge, triage, duplicate, SLA field changes `sla_due_at`) | `issue.deleted` | Archive is an `update` with `archived_at` set (as Linear) |
| `Comment` | `comment.created`; `comment.visibility_changed` to external (default audience) | `comment.updated`, `comment.resolved`, `comment.unresolved` | `comment.deleted`; `comment.visibility_changed` to internal (default audience) | Internal comments only with `include_internal` |
| `Reaction` | `reaction.added` | — | `reaction.removed` | |
| `IssueLabel` | `label.created` | `label.updated`, `label.archived` | `label.deleted` | Adding/removing a label on an issue is `Issue/update` |
| `Attachment` | `attachment.created`, `git_link.created` | `attachment.updated`, `attachment.visibility_changed`, `git_link.updated` | `attachment.removed`, `git_link.removed` | Git PRs appear as attachments of kind `git` (Linear parity) |
| `Project` | `project.created`, `project.restored` | `project.updated` and the fine-grained project events | `project.deleted` | `project.progress_recomputed` is not sent (poll or use `updated_at`) |
| `ProjectUpdate` | `project_update.created` | `project_update.updated` | `project_update.deleted` | |
| `Document` | `document.created`, `document.restored` | `document.updated`, `document.content_saved` (debounced 60 s), `document.version_restored` | `document.deleted` | |
| `Cycle` | `cycle.created` | `cycle.updated`, `cycle.started`, `cycle.cooldown_started`, `cycle.completed`, `cycle.completion_undone` | `cycle.deleted` | |
| `Customer` | `customer.created`, `customer.merge_reverted` | `customer.updated`, tier/owner/health/sla-binding changes, `customer.merged` (target) | `customer.deleted`, `customer.merged` (source) | Financial fields behind `include_internal` |
| `CustomerRequest` | `customer_request.created` | `customer_request.updated`, `.linked`, `.unlinked` | `customer_request.deleted` | |
| `User` | `member.joined` | `member.profile_updated`, `member.removed` (status) | — | People profile |
| `IssueSLA` | `issue_sla.set` (`action = set`) | `issue_sla.at_risk` (`action = high_risk`), `issue_sla.breached` (`action = breached`) | — | The only resource with non-CRUD actions (12-api) |
| `OAuthApp` | — | — | — | Only `action = revoked` from `oauth_app.revoked` |
| `Release` (Draqen) | `release.created` | `release.updated`, `.state_changed`, `.released`, `.notes_updated`, `.notes_published` | `release.deleted` | |
| `Component` (Draqen) | `component.created` | `component.updated`, `component.archived` | `component.deleted` | |
| `RuleRun` (Draqen) | `rule_run.completed`, `rule_run.failed` | — | — | Immutable; never sent for `dry_run` |
| `Member` (Draqen) | `member.joined`, `member.placeholder_claimed` | `member.role_changed`, `member.suspended`, `member.unsuspended`, `member.ownership_transferred`, `member.guest_expired` | `member.removed` | |
| `Worklog` (proposed, D-evt-8) | `worklog.created` | `worklog.updated` | `worklog.deleted` | |
| `IssueRelation` (proposed) | `issue_relation.created` | — | `issue_relation.deleted` | |
| `Milestone` (proposed) | `milestone.created` | `milestone.updated` | `milestone.deleted` | |
| `KbArticle` (proposed) | `kb_article.created`, `kb_article.published` (first) | `kb_article.updated`, `kb_article.version_restored` | `kb_article.unpublished`, `kb_article.deleted` | Only published articles are delivered |

### 4.2 Event to notification type and default recipients

Types come from `ui/inbox.md` section 2 (all on by default). Additions marked **(+)** are proposals (D-evt-10). Customer-member types use `ticket_*`.

| Type | Source events | Default recipients | Never to | Group key |
|---|---|---|---|---|
| `mention` | `comment.created`, `comment.updated` (new mentions), `issue.content_changed`, `project_update.created/updated`, `document.created`, `document.content_saved`, `customer.note_added` | users in `mention_user_ids` (resolved via group mentions if enabled) who can read the target | the actor; customers on internal text (mention of a customer in an internal comment never notifies them) | `issue:{id}` |
| `reply` | `comment.created` (any), `comment.resolved`, `comment.visibility_changed` (to external) | issue subscribers, thread participants (parent author, previous repliers), assignees, reporter | actor; users who lack read access; for `visibility=internal` comments: customers | `issue:{id}` |
| `assignment` | `issue.assignee_added`, `issue.assignee_removed`, `project.lead_changed`, `project.member_added`, `customer.owner_changed` | the user assigned/unassigned/made lead/member | actor (unless prefs "notify me of my own changes") | `issue:{id}` or `project:{id}` |
| `status_change` | `issue.status_changed`, `issue.reopened`, `issue.duplicate_marked`, `issue.merged` | issue subscribers (includes creator, assignees, mentioned, commenters) | actor; customers | `issue:{id}` |
| `customer_reply` | `comment.created` where `is_customer_reply = true` (portal, email, Slack Connect) | assignees, primary assignee first; if unassigned: team support queue watchers (`servicedesk.read` + team members who subscribed to the queue); subscribers | actor; the customer | `issue:{id}` |
| `sla_warning` | `issue_sla.at_risk`, `issue_sla.escalation_triggered` | assignees; escalation targets (assignee, lead, channel) per policy step | customers | `issue:{id}` |
| `sla_breach` | `issue_sla.breached` | assignees plus team support lead; admin-lockable as mandatory (inbox section 3) | customers | `issue:{id}` |
| `rule_notice` | rule action `notify` (emitted as `rule_run.completed`), `rule_run.failed`, `rule.auto_disabled`, `rule.invalidated`, `rule.updated` (by others), `chat_message.failed`, `loop_run.failed` | rule owner plus whoever the action targets (inbox open question 2, default applied) | customers (unless the action targets a customer contact by email through `email_message`) | `rule:{id}` |
| `system_notice` | `gate.failed`, `issue.batch_applied` (partial), `import_job.*`, `export_job.completed/failed`, `job.completed/failed`, `field.*` job results, `status.deleted`, `integration.status_changed`, `webhook.auto_disabled`, `webhook_delivery.dead`, `usage.limit_*`, `sync_conflict.detected` (queued), `sync_connector.lag_alert`, `email_message.bounced/complained/failed`, `kb_article.review_due`, `kb_article.status_changed`, `member.guest_expiring`, `elevation.*`, `access_review.generated`, `config_version.published`, `security_policy.updated`, `plan.changed`, `license.expiring`, `audit.verified` (broken), `api_key.*`, `issue_sla.overridden`, `issue.triage_unsnoozed`, `release.released`, `customer.health_changed`, `cycle.started/completed`, `report_run.failed`, `file.scan_completed` (infected) | the actor who started the job/action, or admins for tenant-level events (owners and `admin` role holders), or the named owner (key owner, connector owner, article owner) | customers | `system` |
| `access_request` (+) | `access_request.created/approved/denied/expired` | on create: team owners and admins (inbox); on result: requester | customers (cannot file requests) | `access:{request_id}` |
| `project_update` (+) | `project_update.created`, `project.status_changed`, `project.health_changed`, `project.dates_changed`, `project.dependency_added` | project lead, members, project subscribers | customers | `project:{id}` |
| `view_match` (+) | `view.new_match` | the subscriber | — | `view:{id}` |
| `reminder` (+) | `reminder.due` | the user who set it | — | `issue:{id}` |
| `ticket_reply` (customer) | `comment.created` (external, author is staff) | requester contact; contacts who commented; for org mode: customer admins who opted in | internal comments, anyone outside the customer's visibility | `issue:{id}` |
| `ticket_status` (customer) | `issue.status_changed`, `issue.triage_declined`, `issue.reopened`, `issue.visibility_changed` (gained) | requester contact and subscribed contacts | statuses hidden from customers | `issue:{id}` |
| `ticket_survey` (customer) | `csat_survey.sent` | requester contact | — | `issue:{id}` |
| `release_notes` (+, customer) | `release.notes_published` (audience customers) | customer contacts of subscribed orgs | — | `release:{id}` |

Recipient resolution (one place, `internal/notify/recipients`): (1) candidate set from the table; (2) remove actor unless self-notify; (3) remove users without read permission on the entity under the **current** permission state (and for customer recipients apply the entity's customer-visibility predicate); (4) apply `notification_prefs` per channel (user prefs, workspace/team defaults, admin overrides with `locked_by_admin` which cannot be disabled by the user); (5) apply suppression: same `(user, issue, type)` within the same `chain_id` is deduplicated, quiet hours defer push/Slack, snooze applies to the row not the creation; (6) write `notification.created` (the row drives unread count via `RT` on the user channel); (7) enqueue channel sends. Per-type retraction: `comment.deleted` and `issue.deleted` retract unread rows (`notification.deleted reason=retracted`). Grouping by issue is a read-time feature using `group_key`.

### 4.3 Event to rule trigger

Trigger ids are the registry keys used in `rules.trigger` (ui/admin-automation section 2 and R7.1). Fields in parentheses are filters configured on the trigger.

| Trigger id | Fed by events | Trigger filters | Notes |
|---|---|---|---|
| `issue_created` | `issue.created` | team, type, source, project | Runs after commit (D-evt-4); default assignee and SLA start are services, not rules |
| `issue_updated` | `issue.updated`, `issue.moved`, `issue_relation.created`, `attachment.created`, `git_link.created`, `issue.triage_accepted` | `changed` includes field | One evaluation per issue per transaction |
| `issue_status_changed` | `issue.status_changed`, `issue.completed`, `issue.canceled`, `issue.reopened`, `issue.triage_declined`, `issue.duplicate_marked` | from status/category, to status/category, via | Cascade "parent done when children done" listens here |
| `issue_field_changed` | `issue.priority_changed`, `issue.assignee_added/removed`, `issue.primary_assignee_changed`, `issue.label_added/removed`, `issue.component_added/removed`, `issue.project_changed`, `issue.milestone_changed`, `issue.cycle_changed`, `issue.parent_changed`, `issue.type_changed`, `issue.estimate_changed`, `issue.due_date_changed`, `issue.field_changed`, `issue.customer_changed`, `issue.title_changed`, `issue.content_changed`, `issue.resolution_changed`, `worklog.created` (time_spent), `issue.reporter_changed` | field key, from/to value ("changed from/to" condition) | |
| `comment_added` | `comment.created` | visibility (internal/external), author type (customer/staff/app), source | "Reopen on customer reply" uses visibility=external + author=customer |
| `schedule` | `rule_schedule.fired`, `rule_delay.fired` (resumes a run) | cron or relative expression, scope filter | Relative "stale N days" rules run as scheduled filter scans |
| `sla_warning` | `issue_sla.at_risk`, `issue_sla.escalation_triggered` | kind, pct step | |
| `sla_breached` | `issue_sla.breached` | kind | |
| `git_pr_event` | `git_pr.opened`, `.ready_for_review`, `.review_submitted`, `.checks_changed`, `.merged`, `.closed`, `.reopened` | `pr_event`, repo, base branch | R4.5 status mappings are seeded rules on `merged` and `opened` |
| `incoming_webhook` | `webhook_in.received` (status accepted) | rule endpoint | `Webhook-Id` idempotency already applied by the endpoint |
| Phase 4 loop triggers (reserved) | `project.created`, `project.status_changed`, `project_update.created`, `cycle.created`, `cycle.started`, `cycle.completed`, `release.created`, `release.state_changed`, plus chat message events | per loop | Layer 2 (agent loops), 09-automation |

Events never feeding rules: all `rule_*`, `notification.*`, `webhook*`, `email_message.*`, `export_*`, `import_job.progress`, config and identity events.

### 4.4 Event to SSE invalidation

Wire format of `GET /v1/events` (12-api section 10), one SSE message per `change_log` row the client may see:
```
id: 482913
event: invalidate
data: {"type":"Issue","id":"0192...","sync_id":482913,"action":"update","scope":{"team_id":"0191...","issue_id":"0192..."}}
```
`type`, `id`, `sync_id` are the contract fields; `action` (`create`, `update`, `remove`) and `scope` are additive. `Last-Event-ID` resumes from `change_log`; polling `GET /v1/events/poll?since=<sync_id>` returns the same objects as an array. The payload never carries entity data (refetch hint only).

Channels (`?channels=` query, default `ws,inbox,user`): `ws` workspace-wide invalidations the viewer may see; `issue:<id>` child changes of an open issue (comments, attachments, worklogs, SLA, relations, reactions, git links, subscribers) so the detail view updates without reloading lists; `queue:<team_id>` support queue changes (issue changes with customer or SLA); `inbox` the viewer's `Notification` rows; `user` favorites, prefs, subscriptions; `job:<id>` import/export/job progress; `sys` config and authz invalidations (`Config`, `Authz`). Customer connections get only `ws` rows whose `audience.customer_ids` or `contact_ids` include them, plus `issue:<id>`, `inbox`, `user`.

| `type` | Written by (event rollups and entity-level events) | Channels | Parent `Issue` row also written |
|---|---|---|---|
| `Issue` | `issue.created`, `issue.updated`, `issue.deleted`, `issue.restored`, `issue.visibility_changed`, `issue.batch_applied`, `issue.reordered`, `issue.merged`, `issue.triage_*`, `issue_sla.*` (list SLA column) | `ws`, `issue:<id>`, `queue:<team>` | n/a |
| `Comment` | `comment.created/updated/deleted/visibility_changed/resolved/unresolved` | `issue:<id>` | yes (comment count) |
| `Reaction` | `reaction.added/removed` | `issue:<id>` | no |
| `Attachment` | `attachment.*`, `git_link.*` | `issue:<id>` | yes (counts) |
| `Worklog` | `worklog.*` | `issue:<id>` | yes (time spent) |
| `IssueRelation` | `issue_relation.*` | `issue:<id>` (both ends) | yes |
| `Subscriber` | `subscriber.added/removed` | `issue:<id>`, `user` | no |
| `Checklist` | `checklist_item.*` | `issue:<id>` | yes (progress) |
| `IssueSLA` | `issue_sla.*` | `issue:<id>`, `queue:<team>` | yes |
| `IssueLabel`, `Component`, `Milestone` | `label.*`, `component.*`, `milestone.*` | `ws` | no |
| `Project`, `ProjectUpdate` | `project.*`, `project_update.*`, `project.progress_recomputed` | `ws` | no |
| `Cycle` | `cycle.*`, `capacity.updated` | `ws` | no |
| `Release` | `release.*` | `ws` | no |
| `Document` | `document.updated/created/deleted/content_saved/version_restored` | `ws` | no |
| `KbArticle`, `KbCategory` | `kb_article.*`, `kb_category.*` | `ws` | no |
| `View`, `Dashboard` | `view.*`, `dashboard.*`, `dashboard_widget.*` | `ws`, `user` | no |
| `Customer`, `CustomerRequest` | `customer.*`, `customer_request.*` | `ws` | request links: yes (demand count) |
| `Notification` | `notification.created/read/unread/all_read/snoozed/unsnoozed/archived/deleted` | `inbox` | no |
| `Favorite`, `Prefs` | `favorite.*`, `user_prefs.updated`, `notification_prefs.updated`, `view.subscribed/unsubscribed` | `user` | no |
| `Team`, `Member`, `Group` | `team.*`, `member.*`, `group.*`, `role_assignment.*` | `ws`, `sys` | no |
| `Rule`, `RuleRun` | `rule.*`, `rule_run.*` | `ws` (admins only) | no |
| `Webhook`, `Integration`, `SyncConnector` | `webhook.*`, `integration.*`, `sync_connector.*` | `ws` (admins only) | no |
| `Job` | `job.*`, `import_job.*`, `export_job.*` | `job:<id>`, `ws` (admins) | no |
| `Config` | `config_version.published/restored`, `workflow.*`, `status.*`, `field.*`, `field_config.updated`, `issue_type.*`, `setting.updated`, `terminology.updated`, `branding.updated`, `regional.updated`, `sla_policy.*`, `notification_default.updated` | `sys`, `ws` | no |
| `Authz` | `authz.invalidated`, `role.published`, `role_assignment.*`, `elevation.*` | `sys` | no |

Throttling: the stream Lambda coalesces `change_log` rows per `(type, id)` per 250 ms window; the client refetches visible windows after its own mutation using `last_sync_id`.

---

## 5. Outbox topics, queues and workers

Naming: `dq-{stage}-<queue>` on SQS and Cloud Tasks; in Postgres mode `jobs.queue` is the bare name. The relay chooses topics with a generated, static route table (`internal/events/routes_gen.go`) built from the columns of section 3; a consumer that does not apply to an event is never invoked.

### 5.1 Event queues (`worker-events` Lambda, container `cmd/worker --role=events`)
| Queue / topic | Event routing (patterns) | Handler | Batch / visibility | Max concurrency | Max receives then DLQ | Group key (ordering) |
|---|---|---|---|---|---|---|
| `events-webhooks` | events with a WH mapping (4.1) | `webhooks.Dispatch` | 10 / 30 s | 5 (per-host politeness, 2 per webhook) | 5 | `webhook_id` (Postgres mode) |
| `events-notifications` | events with an NT mapping (4.2) | `notify.Fanout` | 10 / 30 s | 5 | 5 | `user_id` is resolved inside; message group = `scope.issue_id` |
| `notify-email` | `notification.created` for channel email | `notify.SendEmail` (EmailSender adapter) | 10 / 60 s | 3 (SES rate) | 5 | none |
| `notify-slack` / `notify-teams` | `notification.created` for chat channels, `chat_message.*` posts | `notify.SendChat` | 5 / 30 s | 2 (provider rate limits, 1 msg/s per channel) | 5 | channel id |
| `notify-push` | `notification.created` for web push | `notify.SendPush` | 10 / 30 s | 3 | 3 | none |
| `events-rules` | events with an RL mapping (4.3) | `rules.Evaluate` | 1 / 120 s | 5 | 3 (runs recorded as failed) | `scope.issue_id` (serial per issue) |
| `events-sla` | `issue.created/status_changed/priority_changed/type_changed/customer_changed/completed/canceled/reopened/deleted/restored`, `issue.triage_*`, `comment.created`, `comment.visibility_changed`, `status.updated`, `sla_policy.*`, `sla_calendar.*`, `sla_holiday.*`, `customer.tier_changed`, `customer.sla_binding_changed`, `issue_sla.overridden` | `sla.Apply` | 10 / 30 s | 3 | 5 | `scope.issue_id` |
| `events-analytics` | AN-marked events | `analytics.Append` | 100 / 60 s | 2 | 5 | none |
| `events-sync` | rollups of entities in a connector scope, `comment.created`, `issue.deleted` | `sync.Push` | 5 / 120 s | 2 (external rate limits) | 5 | `entity_id` (FIFO optional, D-evt-6) |
| `events-index` | rollups, `file.text_extracted`, `kb_article.*`, `document.*`, `comment.*` | `index.Upsert`, `embedding.Enqueue` | 25 / 60 s | 2 | 5 | none (version guard) |
| `events-rollups` | `issue.completed/canceled/reopened/parent_changed/cycle_changed/project_changed/milestone_changed/estimate_changed/created/deleted`, `cycle.*`, `capacity.updated` | `rollups.Recompute` | 25 / 60 s | 2 | 5 | scope key (project/cycle/parent) |
| `events-views` | `issue.created`, `issue.updated`, `project.updated`, `customer.updated` | `views.Match` (batched 5 min) | 25 / 120 s | 1 | 5 | none |
| `events-publish` | `kb_article.published/unpublished/updated/deleted`, `kb_category.*`, `release.notes_published`, `share_link.*` (roadmap, release notes) | `publish.Render` | 5 / 120 s | 2 | 3 | `(resource_type, resource_id)` |
| `events-config` | `config_version.*`, `authz.invalidated`, `setting.updated`, `entitlement.changed`, `plan.changed`, `role.published`, `notification_default.updated`, `retention_policy.updated` | `cache.Invalidate` | 10 / 30 s | 2 | 5 | none |
| `events-audit-siem.fifo` | rows written by audit (AU) when a sink exists | `siem.Stream` | 10 / 60 s | 1 per workspace | 5 | `workspace_id` |

### 5.2 Job queues (`worker-jobs` Lambda, up to 15 min, more memory; container `--role=jobs`)
| Queue | Jobs | Notes |
|---|---|---|
| `jobs-import` | `import_job` chunks (private path, 250 items per chunk, one `sync_id` per chunk), rollback, dry run | resumable by chunk checkpoint; rate-limit aware |
| `jobs-export` | workspace/view/compat/scheduled exports | size-capped by plan; writes to S3 |
| `jobs-reports` | dashboard snapshot render (PNG/PDF/CSV), scheduled report send | headless render in container image only |
| `jobs-bulk` | status replacement, field convert/backfill, SLA recalculation, visibility recompute, label delete, team archive move, customer merge, release issue move, blueprint apply, cycle rollover | each emits `job.*` |
| `jobs-translate` | batch translation (KB, glossary re-apply), translation cache warm | provider budget cap |
| `jobs-index` | full reindex, embedding backfill (`embedding_backfill`) | low priority |
| `jobs-maintenance` | retention purge, partition maintenance, trash purge, auto-archive, notification retention | daily, via `scheduler` |
Postgres `jobs` row: `(id, queue, workspace_id, kind, payload jsonb, run_at, group_key, attempts, max_attempts, locked_by, locked_until, state)`; idempotency by `(queue, workspace_id, idempotency_key)`.

### 5.3 Other entry points that **produce** events
| Function | Produces |
|---|---|
| `api` | all user, API key, OAuth app and MCP mutations |
| `email-in` (SES inbound) | `email_message.received` then calls the same services as the API (`issue.created`/`comment.created` with `origin.type = email`) |
| `api` (edge handlers) | `/v1/integrations/{git,slack,teams}/events` -> `integration_event.received` and git/chat events; `/v1/webhooks/in/{rule_id}` -> `webhook_in.received` |
| `scheduler` | every timer event in section 6 |
| `worker-events` | notification, rule run, SLA, delivery and derived events (`issue.completed` is derived by the issues service in the same transaction as the status change, not by a worker) |
| `stream` | none (read-only on `change_log`) |

---

## 6. Scheduled and timer events

Pattern: **tick + indexed due column**, not one schedule per record. Each tick is an EventBridge Scheduler rule (AWS), a Cloud Scheduler job (GCP) or an in-process ticker with advisory-lock leader election per tick name (container). A tick claims due rows with `UPDATE ... WHERE due_at <= now() ... RETURNING` (or `SKIP LOCKED`), emits events with `actor.type = system`, `origin.type = scheduler`, and an `IK T` idempotency key built from the due timestamp, so a tick that fires twice emits once. Minimum cadence on EventBridge Scheduler is one minute; timer accuracy is therefore **within about 60 seconds plus queue latency**.

| Tick (scheduler target) | Cadence | Selects (index) | Emits | Notes |
|---|---|---|---|---|
| `tick-outbox` | 1 min | `outbox.relayed_at IS NULL AND created_at < now() - 5 s` | (relay only) | sweeper for crashed kicks |
| `tick-sla` | 1 min | `issue_sla.next_check_at <= now()` (partial index on active, unpaused) | `issue_sla.at_risk`, `issue_sla.escalation_triggered`, `issue_sla.breached`; sets next `next_check_at` to the next escalation or due time | business-hours aware via calendar; paused SLAs have null `next_check_at` |
| `tick-rule-delays` | 1 min | `rule_delays.resume_at <= now() AND state='pending'` | `rule_delay.fired` (condition re-check), `rule_delay.canceled` (reason `expired` past max 30 days default, instance cap 365) | resume feeds `events-rules` |
| `tick-rule-schedules` | 1 min | `rules.next_fire_at <= now() AND enabled` | `rule_schedule.fired` | cron and relative expressions; project-update reminder template is one of these |
| `tick-snooze` | 1 min | `notifications.snoozed_until`, `reminders.remind_at`, triage `snoozed_until` | `notification.unsnoozed`, `reminder.due`, `issue.triage_unsnoozed` | |
| `tick-expiry` | 1 min | `role_assignments.expires_at`, `elevations.granted_until`, `members.guest_expires_at`, `invitations.expires_at`, `share_links.expires_at`, `api_keys.expires_at` (and 7-day warning), `access_requests.expires_at`, `export_jobs.expires_at`, `kb_articles.publish_at`, `csat_surveys.send_at/expires_at` | `role_assignment.expired`, `elevation.reverted`, `member.guest_expiring`, `member.guest_expired`, `invitation.expired`, `share_link.expired`, `api_key.expiring`, `api_key.expired`, `access_request.expired`, `export_job.expired`, `kb_article.published` (scheduled), `csat_survey.sent`, `csat_survey.expired` | elevation reverts must not lag more than ~1 min |
| `tick-webhook-retries` | 1 min | `webhook_deliveries.next_attempt_at <= now()` (1 min, 1 h, 6 h after first failure) | `webhook_delivery.failed/succeeded/dead` | SQS delay cap is 15 min so retries live in the table |
| `tick-digest` | 15 min | `notification_digests.next_send_at` in user timezone | `notification.digest_sent` | quiet hours respected |
| `tick-cycles` | hourly | team-local time vs `cycle_settings` (start day, length, cooldown, auto-create N ahead) | `cycle.created` (auto), `cycle.started`, `cycle.cooldown_started`, `cycle.completed` (auto, then `jobs-bulk` rollover) | team timezone; `cycle.completed` carries `undo_until = +24 h` |
| `tick-reports` | 5 min | `dashboard_schedules.next_run_at`, `export_schedules.next_run_at` | enqueue `jobs-reports`/`jobs-export` -> `report_run.completed/failed`, `export_job.requested` | recipient allow-list enforced |
| `tick-views` | 5 min | `view_subscriptions.last_checked_sync_id` | `view.new_match` | batches matches into one notification |
| `tick-sync` | 5 min (1 min when polling fallback on) | `sync_connectors.next_poll_at`, lag per connector | `sync_event.received` (poll), `sync_connector.lag_alert`, `sync_connector.drift_detected` | webhooks are primary, polling by `updated_at` is the fallback |
| `tick-integrations` | 1 min (IMAP poll), 5 min (health, DNS verify) | `integrations.next_check_at`, `email_domains.next_check_at` | `email_message.received` (IMAP), `integration.status_changed`, `email_domain.verification_changed`, `workspace_domain.verified` | SES inbound is push, not a tick |
| `tick-daily` | hourly, acts for workspaces whose local hour matches the setting | per-workspace daily job markers | `cycle.snapshot_taken`, `rollup.recomputed`, `customer.health_changed`, `kb_article.review_due`, `access_review.generated`, `blueprint.update_available`, `license.expiring`, `usage.limit_cleared` (period rollover), `usage.limit_warning` checks | idempotent via `daily_job_runs(job, day)` |
| `tick-audit-anchor` | hourly | per-workspace new audit rows | `audit_anchor.written` | writes to S3 Object Lock bucket |
| `tick-retention` | daily 02:00 UTC | retention policies | `issue.purged`, `issue.archived` (auto-archive closed), `notification.deleted` (retention), `rule_run`/`webhook_delivery`/`sync_log` purge, `retention.purge_completed`, `system.partition_maintained` | partition create/drop for monthly-partitioned tables and daily `outbox` |
| `tick-health` | 1 min | outbox lag, queue ages | `system.outbox_lag_alert`, `system.health_changed` | alarms in the CDK stack |

Rule delays: a pending delay survives rule edits until `rule.published` changes the step (then `rule_delay.canceled reason=rule_changed`); the condition is re-evaluated at fire time against current state; the maximum is a workspace setting (default 30 days, instance cap 365).

---
## 7. Customer-visibility filtering rules for events, notifications and webhooks

Source decisions: R1.3, R8.3 (+ confirmations), ADR-008, issue-detail section 7, admin-access section 6, 12-api section 9. Customers are members of type `customer`; guests are members of type `guest`.

| # | Rule |
|---|---|
| R1 | **Default deny.** `visibility = internal` events never reach a customer audience, in any channel (webhook default projection, customer notifications, customer SSE, external Slack/Teams channels, share links, exports with redaction). |
| R2 | **Audience is computed at emit time** from the entity snapshot and written to `audience`: `customer_ids` = customer orgs whose predicate matches, where predicate = `is_visible_to_customer` AND NOT carries the `hide_from_customers` label AND `issue.customer_id` = org (mode `org`) or requester in the contact set (mode `own`, then `contact_ids`) AND the org's `visibility_filter` AST matches. The emitter evaluates it **before and after** the change; a difference emits `issue.visibility_changed` with `customer_ids_before/after`. |
| R3 | **Field projection.** The customer projection keeps only fields whose `field_configs.customer_visible = true` for the issue's team and type, resolved with the published `cfg` version recorded in the envelope (so replays and redeliveries project the same way). Customer-editable does not widen visibility. |
| R4 | **`updated_from` and `changed[]` are projected the same way.** If no visible field changed, the customer audience gets no event (no empty updates). |
| R5 | **Comments:** only `visibility = external` reaches customers. `comment.created` internal is `internal`. `comment.visibility_changed` is synthesised for customers as create (to external) or remove (to internal). Replies to an internal thread root are internal. |
| R6 | **People:** assignee names follow `show_assignee_to_customers` (team override, workspace default: team name only): `names`, `team`, `hidden`. Reporter is shown as the requester contact. Role fields, subscribers, creator and mentions of staff are removed. |
| R7 | **Statuses:** a status hidden for the customer role (`status_visibility`) is replaced by its category label; transitions are not exposed. |
| R8 | **Attachments and worklogs:** only `visibility = customer` items, and worklogs only when the team enables customer-visible worklogs. File URLs in customer payloads are short-lived presigned links created at read time, never stored in the event. |
| R9 | **Never customer-visible:** SLA internals (`issue_sla.*`, policy), rule runs, subscribers, git links, estimates/time (unless the field is configured visible), project/cycle/milestone (unless a field config exposes them), other orgs, origin external ids, `sort_key`, `version`. |
| R10 | **Notifications to customers** use `ticket_reply`, `ticket_status`, `ticket_survey`, `release_notes` only; email templates contain external text only; the subject carries the `[DQ-123]` token; internal comment notifications are never created for customer users, even if mentioned. |
| R11 | **Webhooks (decided Nov 16):** by default Class A resources use the customer-safe projection and exclude internal comments and customer-hidden fields; Class B resources are delivered in full except permission-gated fields. `include_internal` (permission `webhook.internal.enable`, shown with a warning, audited by `webhook.internal_access_changed`) switches Class A to the full internal shape. |
| R12 | **Slack/Teams:** each channel is marked `internal` or `external`; external channels (including Slack Connect) receive only the customer projection; internal comments are never posted to external channels; thread sync posts external comments only unless a mapping opts in to internal. Channel routing messages use the customer projection when the route target is external. |
| R13 | **Realtime:** the stream Lambda sends a `change_log` row to a customer connection only if the connection's org/contact is in `audience`; guests only for `shared_user_ids`. Invalidations carry no data, but ids and types are themselves filtered. |
| R14 | **Gain and loss of visibility:** gain produces `create` semantics for customer audiences (webhook `Issue/create`, SSE row, `ticket_status` notification once), loss produces `remove` (webhook `Issue/remove`, SSE `remove`, no notification). A change of the hide label, a customer's mode/filter or the assignee display setting runs the `visibility` job which re-emits `issue.visibility_changed` per affected issue in chunks (`origin.type = system`, `suppress = [notifications, rules]`). |
| R15 | **Search and analytics:** indexes carry `audience`; customer queries add the same predicate server-side and cannot remove it. The analytics sink is staff-only; customer-facing dashboards or shared roadmaps evaluate the predicate in the query spec; shared roadmap and release notes links exclude internal items. |
| R16 | **Exports:** `redact_customer_data` option removes contact emails, financial fields and customer names from staff exports; customer view exports apply the viewer predicate. |
| R17 | **Config events are internal** (workflow, field, role, rule, integration, webhook, import/sync, audit): never customer-visible and never sent to default webhooks except where 4.1 says (Release, Component, ... Class B). |
| R18 | **Draft, triage and merge:** a declined or duplicated ticket stays visible to the requester with the configured external reason (`issue.triage_declined`, `issue.duplicate_marked`); `issue.merged` shows the target key only if the target is visible to that customer, otherwise the ticket appears closed. |

### 7.1 Projection profiles (`P-*`)
| Profile | Fields kept for customer audience |
|---|---|
| `P-ISSUE` | `id, identifier, number, url, issue_type_id, title, created_at, updated_at, archived_at`; `status {id, name or category label, category}` (R7); `priority` if visible; `description.text`, `acceptance_criteria.text`, `resolution_notes.text`, `resolution` if their configs are customer-visible; `assignees` per R6; `requester_contact_id`; `label_ids` filtered to customer-visible labels (never the hide label); `component_ids`, `due_date`, `estimate`, `custom_fields[key]` only when customer-visible; `attachment_count` of customer-visible attachments; `customer_id` (own org) |
| `P-ISSUE-LITE` | the subset of `P-ISSUE` named in the event's `changed`/payload; dropped if empty (R4) |
| `P-VIS` | `issue_id, identifier, gained or lost` only; on gain the consumer then fetches `P-ISSUE` |
| `P-TRIAGE` | `issue_id, identifier, reason_text` when "show decline reason" is on (default on, configurable) |
| `P-COMMENT` | `id, issue_id, parent_comment_id, body.text, author {display_name, avatar} (staff shown per R6), created_at, edited_at, attachment ids (customer-visible)` for `visibility = external` only |
| `P-REACTION` | `id, target_id, emoji, user display` when the target is customer-visible |
| `P-ATTACH` | `id, title, mime, size_bytes, url (presigned at read), created_at` for `visibility = customer` |
| `P-WORKLOG` | `id, time_spent_s, started_at, description.text` when worklogs are customer-visible |
| `P-RELATION` | `type, other issue key and title` when the other end is visible to the same customer |
| `P-LABEL`, `P-COMPONENT` | `id, name, color` when configured customer-visible |
| `P-VIEW` | for views shared to a customer org: `id, name, entity_type`; items still pass the visibility predicate |
| `P-KB` | `article id, slug, title, language, url, audience` for `public` or `customers` audience; never `internal` |
| `P-RELNOTES` | `release id, name, released_at, notes.text, url` for audience `customers` or `public` |
| `P-CSAT` | own `survey_id, issue_identifier, score, comment` |
| `P-NOTIF` | own customer-type notification rows (`ticket_*`) |

---

## 8. Traceability: UI page action to events

Every action in the page docs maps to at least one event, or is marked **read** (no state change) or **ephemeral** (section 1.8). Events in `backticks` exist in section 3. "+" means "together with". Cascades (rules, SLA start, rollups, notifications) are in sections 3 and 4 and are not repeated per row.

### 8.1 `ui/shell.md`, `ui/preferences.md`, `ui/responsive-pwa.md`
| Action | Event(s) |
|---|---|
| Workspace switcher, search, command menu navigation, fullscreen toggle, breadcrumbs, back/forward | read / ephemeral |
| New issue button, `C`, command menu "create" | `issue.created` |
| Pin/unpin favourite (`Shift+F`), drag to reorder favourites | `favorite.added`, `favorite.removed`, `favorite.reordered` |
| Sidebar reorder, hide, collapse groups, reset layout | `user_prefs.updated` |
| Admin sets workspace default layout and locks | `setting.updated` (key `shell_layout`) |
| Undo toast (`Mod+Z`) | `issue.undo_applied` + inverse events |
| Bell badge, unread count, quick panel | `notification.*` via `RT` (user channel) |
| Theme, density, language, timezone, formats, first weekday, font, accessibility, home page, behaviour toggles, shortcut rebinding, translation preferences | `user_prefs.updated` |
| Notification matrix, digest, quiet hours, snooze defaults | `notification_prefs.updated` |
| Profile (name, avatar, role titles) | `member.profile_updated` |
| Personal API keys | `api_key.created`, `api_key.rotated`, `api_key.revoked` |
| Connected accounts (Slack, Teams, Git providers) | `external_account.linked`, `external_account.unlinked` |
| Sessions/devices revoke, sign-out everywhere, 2FA status | `auth.session_revoked`, `auth.two_factor_changed` |
| Web push enable/revoke per device (PWA) | `push_subscription.registered`, `push_subscription.revoked` |
| Offline queued writes replayed on reconnect | the normal events of each write, carrying the client `Idempotency-Key`; `issue.batch_applied` for bulk |
| Camera/photo attach, paste screenshot | `file.upload_completed` (source camera/paste) + `attachment.created` |
| PWA install, service worker, offline banner, voice-to-text | ephemeral |

### 8.2 `ui/issue-list.md`, `ui/views-search-home.md`
| Action | Event(s) |
|---|---|
| Inline pickers (status, priority, assignee, labels, project, cycle, milestone), hover `I` assign to me | `issue.status_changed`, `issue.priority_changed`, `issue.assignee_added`/`issue.assignee_removed`, `issue.label_added`/`issue.label_removed`, `issue.project_changed`, `issue.cycle_changed`, `issue.milestone_changed` + `issue.updated` |
| Table-mode inline cell edit | the matching fine-grained events + `issue.updated` |
| Drag between groups/columns (changes a field); drag blocked by gate | `issue.status_changed` or other field event; `gate.failed` |
| Manual reorder | `issue.reordered` |
| Context menu: move team, create sub-issue, delete, archive | `issue.moved`, `issue.created` (+ `issue.parent_changed` when converting), `issue.deleted`, `issue.archived` |
| Context menu: copy link/key/branch name, open peek, quick look | read |
| Bulk bar (status, assignee, priority, labels, project, cycle, move, archive, delete) | `issue.batch_applied` + per-item events |
| Inline quick add (group/column context), board column quick-add | `issue.created` |
| Triage tab: accept `1`, decline `2`, duplicate `3`, snooze `H` | `issue.triage_accepted`, `issue.triage_declined`, `issue.duplicate_marked`, `issue.triage_snoozed` (+ `issue.triage_unsnoozed` timer) |
| Support queue: claim `I`, claim next, auto-assign | `issue.assignee_added` (source claim/rule) |
| Save view `Alt+V`, edit filter/display, delete | `view.created`, `view.updated`, `view.deleted` |
| Share view with people/groups/roles/teams/workspace/customer orgs | `view.shared` |
| Restore view version | `view.version_restored` |
| Subscribe to view; digest | `view.subscribed`, `view.unsubscribed`, `view.new_match` |
| Pin view as team tab or sidebar item; admin hide/reorder system tabs | `view.pinned`, `view.unpinned`, `setting.updated` |
| View share link (token, expiry, public snapshot), revoke | `share_link.created`, `share_link.revoked`, `share_link.expired`, `share_link.accessed` |
| Default grouping per team, WIP limits, tab visibility | `setting.updated` |
| Filter builder, text query, search, recents, My issues tabs, Home widgets render | read |
| Home widget layout, default home | `user_prefs.updated` |
| Triage decline with notify requester | `issue.triage_declined` + `comment.created` (external) + `email_message.queued` |
| AI triage suggestions (Phase 4) | `ai_suggestion.created`, `ai_suggestion.accepted`, `ai_suggestion.dismissed` |
| Triage SLA clock | `issue_sla.set`, `issue_sla.breached` |

### 8.3 `ui/issue-create.md`
| Action | Event(s) |
|---|---|
| Create from modal, template, URL deep link, API, customer "New ticket", create more | `issue.created` (source ui/template/portal/api) |
| Sub-issue rows in the same request | `issue.created` per child (same `chain_id`) |
| Attach files on create | `file.upload_completed`, `attachment.created` |
| Default assignee (component/team), self-assign preference, role-field defaults | `issue.assignee_added` (source default_*), `issue.field_changed` (role fields) |
| Customer picker/requester | `issue.customer_changed` (within create snapshot) |
| Convert checklist item/selection to sub-issue | `checklist_item.converted`, `issue.created` (source convert) |
| Required field or gate failure at create | `gate.failed` (no issue created) |
| SLA start, rules after commit, canned notifications | `issue_sla.set`, `rule_run.completed`, `notification.created` |
| Duplicate hints, drafts, resume draft | read / ephemeral (no events, section 3.24) |
| "Similar issue" link as `relates` | `issue_relation.created` |

### 8.4 `ui/issue-detail.md`
| Action | Event(s) |
|---|---|
| Favorite, subscribe `Shift+S`, manage subscribers `Shift+W` | `favorite.added`, `subscriber.added`, `subscriber.removed` |
| Share (link or customer visibility) | `share_link.created`, `issue.visibility_changed` |
| Change type | `issue.type_changed` |
| Edit title | `issue.title_changed` |
| Edit description, acceptance criteria, resolution notes; description history restore | `issue.content_changed` |
| Inline comment on selected text | `comment.created` (is_inline) |
| Checklist add/edit/tick/delete/convert | `checklist_item.created`, `checklist_item.updated`, `checklist_item.completed`, `checklist_item.uncompleted`, `checklist_item.deleted`, `checklist_item.converted` |
| Sub-issues: add, reorder, inline add, drag under parent | `issue.created`, `issue.parent_changed`, `issue.reordered` |
| Relations add/remove | `issue_relation.created`, `issue_relation.deleted` |
| Mark duplicate (dialog), duplicate behaviour | `issue.duplicate_marked` + `issue_relation.created` + `issue.status_changed` |
| Attachments: upload, drag, paste, rename, visibility, delete | `file.upload_completed`, `file.scan_completed`, `attachment.created`, `attachment.updated`, `attachment.visibility_changed`, `attachment.removed`, `file.deleted` |
| Git links: auto-link by key, create branch, PR state/checks | `git_link.created`, `git_link.updated`, `git_link.removed`, `git_branch.created`, `git_pr.*` |
| Customer block: customer org, requester, linked requests, visibility toggle | `issue.customer_changed`, `customer_request.linked`, `customer_request.unlinked`, `issue.visibility_changed` |
| SLA block: view timers, override | read; `issue_sla.overridden` |
| Resolution picker / required resolution on done | `issue.resolution_changed`, `issue.completed`, `issue.canceled` (derived) |
| Restore from archive or trash, undo delete | `issue.unarchived`, `issue.restored` |
| Sidebar: status, priority, assignees, primary, reporter, labels, components, project, milestone, cycle, parent, estimate, due date, versions, environment, custom and role fields | `issue.status_changed`, `issue.priority_changed`, `issue.assignee_added`/`issue.assignee_removed`/`issue.primary_assignee_changed`, `issue.reporter_changed`, `issue.label_added`/`issue.label_removed`, `issue.component_added`/`issue.component_removed`, `issue.project_changed`, `issue.milestone_changed`, `issue.cycle_changed`, `issue.parent_changed`, `issue.estimate_changed`, `issue.due_date_changed`, `issue.field_changed` |
| Status move blocked by gate, gate prompt retry | `gate.failed`, then `issue.status_changed` (via gate_prompt) |
| Time: Worklog tab, inline "Log time", `W`, edit, delete | `worklog.created`, `worklog.updated`, `worklog.deleted` + `issue.field_changed` (time_spent) |
| Comments: post, reply, edit, delete, resolve, reopen thread, internal/external toggle, canned picker, translate, react | `comment.created`, `comment.updated`, `comment.deleted`, `comment.resolved`, `comment.unresolved`, `comment.visibility_changed`, `canned_response.used`, `translation.completed`, `reaction.added`, `reaction.removed` |
| Customer view: edit customer-editable fields, reopen button, external reply | `issue.field_changed`, `issue.reopened`, `comment.created` |
| Origin: unlink from sync | `sync_item.unlinked` |
| Admin disables comment features per workspace/team | `setting.updated` (comment_settings) |
| History, Links tabs, field-config fetch, peek/expand, prev/next | read |
| 409 conflict, offline pending | none (request rejected; replay emits normal events) |

### 8.5 `ui/inbox.md`
| Action | Event(s) |
|---|---|
| Open/read, mark unread (`U`), mark all read (`Alt+U`) | `notification.read`, `notification.unread`, `notification.all_read` |
| Snooze (`H`) and reappear | `notification.snoozed`, `notification.unsnoozed` |
| Archive/delete (`Backspace`, `Shift+Backspace`) | `notification.archived`, `notification.deleted` |
| Unsubscribe from issue (`Shift+S`) | `subscriber.removed` |
| Reminders on issues | `reminder.set`, `reminder.due`, `reminder.canceled` |
| Per-type per-channel prefs, digest, quiet hours | `notification_prefs.updated`, `notification.digest_sent` |
| Admin default, override for user, lock type | `notification_default.updated`, `notification_prefs.updated` (set_by admin) |
| Channel delivery (email, Slack, Teams, push) | `notification.dispatched`, `email_message.queued`, `email_message.sent` |
| Access request routed to Inbox, approve/deny | `access_request.created`, `access_request.approved`, `access_request.denied` |
| Triage keys `1..` in triage inbox | `issue.triage_accepted`, `issue.triage_declined`, `issue.duplicate_marked` |
| Group by issue, filter chips, search in inbox, preview | read |
| Retention of read notifications (60 d) | `notification.deleted` (retention) |

### 8.6 `ui/planning.md`
| Action | Event(s) |
|---|---|
| Create/edit/archive/delete project; status, health, priority, labels, lead, members | `project.created`, `project.updated`, `project.status_changed`, `project.health_changed`, `project.lead_changed`, `project.member_added`, `project.member_removed`, `project.archived`, `project.unarchived`, `project.deleted`, `project.restored` |
| Project from template (milestones, default issues, role defaults, docs, reminder rule off by default) | `project.created` + `milestone.created`, `issue.created`, `document.created`, `rule.created` |
| Progress and burn-up | `project.progress_recomputed` |
| Dependencies | `project.dependency_added`, `project.dependency_removed` |
| Resources | `project.resource_added`, `project.resource_removed` |
| Milestones | `milestone.created`, `milestone.updated`, `milestone.deleted` |
| Project updates feed, update reminders | `project_update.created`, `project_update.updated`, `project_update.deleted`, `rule_schedule.fired` |
| Add issues to project (`Shift+P`) | `issue.project_changed` |
| Cycles: current, list, charts | read (`cycle.snapshot_taken` produces the data) |
| Cycle create/edit/delete, auto-create | `cycle.created`, `cycle.updated`, `cycle.deleted` |
| Cycle start, cooldown, complete (auto/manual), rollover choices, undo 24 h | `cycle.started`, `cycle.cooldown_started`, `cycle.completed`, `issue.cycle_changed` (rollover), `cycle.completion_undone` |
| Planning view: drag/`Shift+C` assign, capacity per member | `issue.cycle_changed`, `capacity.updated` |
| Review notes | `document.created` (scope cycle) |
| Roadmap: drag dates (audited), filters, zoom, export | `project.dates_changed` (audited); read |
| Share roadmap (token, expiry, revoke, org restriction) | `share_link.created`, `share_link.revoked`, `share_link.expired` |
| Releases: create/edit/state, release notes, publish page/Slack/email, move unresolved, delete | `release.created`, `release.updated`, `release.state_changed`, `release.released`, `release.notes_updated`, `release.notes_published`, `release.issues_moved`, `release.deleted` |
| Fix/affects versions on issues | `issue.field_changed` |

### 8.7 `ui/customers-support.md`
| Action | Event(s) |
|---|---|
| Create/edit/delete customer, CSV import, CRM sync, domain auto-join | `customer.created`, `customer.updated`, `customer.deleted`, `import_job.created` (CSV), CRM sync arrives as `customer.created`/`customer.updated` with `source=crm` |
| Contacts: add, edit role, remove, invite | `customer.contact_added`, `customer.contact_updated`, `customer.contact_removed`, `invitation.created` |
| Notes | `customer.note_added`, `customer.note_updated`, `customer.note_deleted` |
| Requests: capture, link to issue, demand count | `customer_request.created`, `customer_request.updated`, `customer_request.linked`, `customer_request.unlinked`, `customer_request.deleted` |
| Tier, contract, SLA policy/calendar binding | `customer.tier_changed`, `customer.contract_updated`, `customer.sla_binding_changed` |
| Owner (account manager) | `customer.owner_changed` |
| Health score and weights | `customer.health_changed`, `setting.updated` (weights) |
| Merge customers, revert in 7 days | `customer.merged`, `customer.merge_reverted` |
| Visibility mode, filter, hide label, assignee display | `customer.visibility_changed` + `issue.visibility_changed` (job) |
| Linked projects | `customer.project_linked`, `customer.project_unlinked` |
| Support queue views (Unassigned, Mine, Breaching soon, Waiting, All), SLA countdown | read |
| Claim ticket, claim next | `issue.assignee_added` |
| Presence and collision warning | ephemeral |
| Agent composer: external reply vs internal note, merge fields, attach | `comment.created` |
| Canned response insert; library CRUD | `canned_response.used`, `canned_response.created`, `canned_response.updated`, `canned_response.deleted` |
| Translate-my-reply preview | `translation.completed` (reply_preview) |
| Send and set status (e.g. Resolve) | `comment.created` + `issue.status_changed` |
| Follow-up reminder | `reminder.set` |
| Merge tickets and undo | `issue.merged`, `issue.merge_undone` |
| CSAT: send after Resolved, response, results | `csat_survey.scheduled`, `csat_survey.sent`, `csat_response.submitted`, `csat_survey.skipped`, `csat_survey.expired` |
| Macros: run, library CRUD | `macro.executed`, `macro.created`, `macro.updated`, `macro.deleted` |
| Tier definitions, queue defaults | `setting.updated` |

### 8.8 `ui/dashboards.md`
| Action | Event(s) |
|---|---|
| Create/rename/delete dashboard, role templates from blueprint | `dashboard.created`, `dashboard.updated`, `dashboard.deleted` |
| Add/configure/move/resize/delete widget | `dashboard_widget.created`, `dashboard_widget.updated`, `dashboard_widget.deleted` |
| Share per user/group/role/team | `dashboard.shared` |
| Share link, TV mode token URL | `share_link.created`, `share_link.revoked`, `share_link.expired` |
| Scheduled email/Slack PNG/PDF; CSV per widget | `dashboard_schedule.created`, `dashboard_schedule.updated`, `dashboard_schedule.deleted`, `report_run.completed`, `report_run.failed`, `export_job.requested` |
| Set as home, favourite | `user_prefs.updated`, `favorite.added` |
| Global filters, drill-down, auto refresh, TV rotation, analytics query | read |
| Rollups feeding widgets | `rollup.recomputed`, `cycle.snapshot_taken` |

### 8.9 `ui/knowledge-docs.md`
| Action | Event(s) |
|---|---|
| KB categories CRUD | `kb_category.created`, `kb_category.updated`, `kb_category.deleted` |
| Article draft, edit, review, publish, schedule, unpublish, archive, delete | `kb_article.created`, `kb_article.updated`, `kb_article.status_changed`, `kb_article.published`, `kb_article.publish_scheduled`, `kb_article.unpublished`, `kb_article.deleted` |
| Versions and restore | `kb_article.version_created`, `kb_article.version_restored` |
| Translations (machine draft then review) | `kb_article.translation_linked`, `translation.completed` |
| Review-due reminder | `kb_article.review_due` |
| Feedback, deflection, search log, popular articles | `kb_feedback.submitted`, `kb_deflection.recorded`, `kb_search.logged` |
| Insert article in reply | `comment.created` |
| Public site render, sitemap | `kb_article.published` + `PS` consumer |
| Documents: create, template, edit title, move, nest, delete, restore | `document.created`, `document.updated`, `document.deleted`, `document.restored`, `doc_template.created`, `doc_template.updated`, `doc_template.deleted` |
| Collaborative editing, presence cursors | ephemeral + `document.content_saved` (compaction) |
| Doc history, restore version | `document.version_created`, `document.version_restored` |
| Doc comments and inline comments, reactions | `comment.created` (target_type document), `reaction.added` |
| Mentions, issue links, embeds | `document.content_saved` (added mentions/links) |

### 8.10 `ui/admin.md`, `ui/admin-workspace.md`, `ui/admin-fields.md`, `ui/admin-workflow.md`, `ui/admin-teams.md`
| Action | Event(s) |
|---|---|
| Draft, diff, validate, publish, restore version (workflow, fields, roles, rules) | `config_version.published`, `config_version.restored`, `config_draft.discarded` |
| Settings pages that save immediately; inheritance override/reset | `setting.updated` |
| Workspace general (name, slug, language); delete, owner transfer | `workspace.updated`, `workspace.delete_requested`, `workspace.deleted`, `member.ownership_transferred` |
| Terminology (14 terms per language) | `terminology.updated` |
| Blueprints: apply at creation, additive re-apply, save custom, export, import, update available | `blueprint.applied`, `blueprint.created`, `blueprint.exported`, `blueprint.imported`, `blueprint.update_available` |
| Branding, custom domain, email templates | `branding.updated`, `workspace_domain.verified`, `email_template.updated` |
| Regional (languages, timezone, formats, weekday, RTL, business hours) | `regional.updated` |
| Workspace security (2FA, providers, SSO domains, session age, IP list, guests, API key policy, webhook policy, upload limit) | `security_policy.updated` |
| Plan, seats, entitlements, usage | `plan.changed`, `entitlement.changed`, `usage.limit_warning`, `usage.limit_reached`, `usage.limit_cleared`, `plan_limit.override_set` |
| Export workspace (Danger zone) | `export_job.requested` |
| Issue types CRUD, enable per team, workflow mapping, hierarchy | `issue_type.created`, `issue_type.updated`, `issue_type.archived`, `issue_type.team_enabled`, `issue_type.team_disabled` |
| Workflows CRUD/clone, statuses CRUD/reorder, SLA-pause flag, default/duplicate status | `workflow.created`, `workflow.updated`, `workflow.deleted`, `status.created`, `status.updated`, `status.reordered` |
| Delete status with replacement, impact, batch job | `status.deleted`, `job.started`, `job.completed` |
| Transition matrix, allowed roles/groups, required comment, gates | `transition.updated`, `gate.created`, `gate.updated`, `gate.deleted` |
| Status visibility per team/role/group | `status.visibility_changed` |
| Change issue type with status mapping dialog | `issue.type_changed` |
| Fields catalogue: create/edit/archive/restore, role fields | `field.created`, `field.updated`, `field.archived`, `field.restored` |
| Fields matrix cells (visible, required, customer visible/editable, edit permission, label, default, placement) | `field_config.updated` |
| Convert type, backfill, usage report | `field.type_converted`, `field.backfill_completed`, `job.started`, `job.completed`; usage report read |
| Role field defaults per team/project | `role_field_default.updated` |
| Teams: create, edit, key change, private, parent, archive, restore | `team.created`, `team.updated`, `team.key_changed`, `team.visibility_changed`, `team.reparented`, `team.archived`, `team.restored` |
| Team members and team role | `team.member_added`, `team.member_removed`, `team.member_role_changed` |
| Team tabs: workflow, cycles, triage, estimates, service desk, defaults, git, collaboration | `setting.updated`, `workflow.updated`, `issue_type.team_enabled`, `git_repo.linked` |
| Labels, components, templates, resolutions, versions admin pages | `label.created`, `label.updated`, `label.archived`, `label.deleted`, `component.created`, `component.updated`, `component.archived`, `component.deleted`, `issue_template.created`, `issue_template.updated`, `issue_template.deleted`, `setting.updated` (resolutions), `release.created` |
| Notification defaults and locks | `notification_default.updated` |
| Config export/import as code | `config_export.created`, `config_import.applied` |
| Instance admin console | `instance_setting.updated`, `license.updated`, `workspace.created` |

### 8.11 `ui/admin-access.md`
| Action | Event(s) |
|---|---|
| Invite (email, bulk CSV), resend, revoke, accept, expire | `invitation.created`, `invitation.bulk_created`, `invitation.resent`, `invitation.revoked`, `invitation.accepted`, `invitation.expired`, `member.joined` |
| Change role, scoped assignments with expiry, revoke | `role_assignment.created`, `role_assignment.updated`, `role_assignment.revoked`, `role_assignment.expired`, `member.role_changed` |
| Suspend, unsuspend, remove, transfer ownership, guest expiry | `member.suspended`, `member.unsuspended`, `member.removed`, `member.ownership_transferred`, `member.guest_expiring`, `member.guest_expired` |
| Groups: create, edit, members | `group.created`, `group.updated`, `group.deleted`, `group.member_added`, `group.member_removed` |
| Roles: clone, edit matrix, scoped overrides, publish, restore, delete, import/export | `role.created`, `role.updated`, `role.published`, `role.version_restored`, `role.deleted`, `authz.invalidated` |
| View as | `view_as.started`, `view_as.ended` |
| Why-can't-I explainer | read |
| Access requests: request, approve with expiry, deny, cancel | `access_request.created`, `access_request.approved`, `access_request.denied`, `access_request.canceled`, `access_request.expired` |
| Temporary elevation | `elevation.granted`, `elevation.reverted` |
| Access review report and sign-off | `access_review.generated`, `access_review.signed_off` |
| Customer orgs, admins, domains, tier, visibility filter | `customer.created`, `customer.updated`, `customer.contact_added`, `customer.visibility_changed` |
| Auth realms: add, edit, test | `auth_realm.created`, `auth_realm.updated`, `auth_realm.deleted`, `auth_realm.tested` |
| Sign-in, failures, 2FA, IP block | `auth.sign_in_succeeded`, `auth.sign_in_failed`, `auth.two_factor_changed`, `auth.ip_blocked` |
| Placeholder users from imports | `member.placeholder_created`, `member.placeholder_claimed` |

### 8.12 `ui/admin-automation.md`
| Action | Event(s) |
|---|---|
| Create, edit metadata, order, stop flag, scope | `rule.created`, `rule.updated`, `rule.reordered` |
| Publish draft, restore version, enable/disable, delete, import/export JSON, template use | `rule.published`, `rule.version_restored`, `rule.enabled`, `rule.disabled`, `rule.deleted`, `rule.imported` |
| Test run (dry run), run once for real | `rule_run.dry_run_completed`, `rule_run.completed` |
| Run history, explainer, overlap checker | read; records `rule_run.completed`, `rule_run.failed`, `rule_run.skipped` |
| Rule metering (monthly runs by plan) | `usage.limit_warning`, `usage.limit_reached` (meter counters are not events) |
| Delay step | `rule_delay.scheduled`, `rule_delay.fired`, `rule_delay.canceled` |
| Schedule trigger | `rule_schedule.fired` |
| Loop guard hit, limit throttle, auto-disable, owner alerts | `rule_run.skipped`, `usage.limit_reached`, `rule.auto_disabled`, `rule.invalidated` |
| Increase limits above default (cost notice) | `plan_limit.override_set` |
| Gates (listed here, edited in workflow editor) | `gate.created`, `gate.updated`, `gate.deleted`, `gate.failed` |
| Incoming webhook endpoint: create, rotate secret, delete, receive | `rule_endpoint.created`, `rule_endpoint.secret_rotated`, `rule_endpoint.deleted`, `webhook_in.received` |
| Channel routing page | `channel_route.created`, `channel_route.updated`, `channel_route.deleted`, `chat_message.posted` |
| Loops (Phase 4, `manage_loops`) | `loop_run.started`, `loop_run.completed`, `loop_run.failed` |
| Rule action notify, comment, set field, create issue, cascade, call webhook | `rule_run.completed` + the produced events (`origin.type = rule`) |

### 8.13 `ui/admin-integrations.md`
| Action | Event(s) |
|---|---|
| Connect, update, rotate credentials, disconnect, health | `integration.connected`, `integration.updated`, `integration.credentials_rotated`, `integration.disconnected`, `integration.status_changed` |
| Git: link repos, branch format, provider webhook events | `git_repo.linked`, `git_repo.unlinked`, `integration_event.received`, `git_commit.pushed` |
| Git: PR open/ready/review/checks/merge/close/reopen | `git_pr.opened`, `git_pr.ready_for_review`, `git_pr.review_submitted`, `git_pr.checks_changed`, `git_pr.merged`, `git_pr.closed`, `git_pr.reopened` |
| Git: key linking, create branch, status mapping seeds | `git_link.created`, `git_link.updated`, `git_link.removed`, `git_branch.created`, `rule.created` |
| Slack/Teams: slash commands, message action, thread sync, unfurl, interactive buttons | `chat_command.received`, `chat_message_action.received`, `chat_thread.linked`, `chat_thread.unlinked`, `comment.created` (source slack/teams), `issue.created` (source slack/teams), mutation events from buttons |
| Slack/Teams: channel routing, posts, failures; per-user linking | `channel_route.*`, `chat_message.posted`, `chat_message.failed`, `external_account.linked`, `external_account.unlinked` |
| Email: provider config, test send, support addresses, domain verification, templates | `integration.updated`, `email_address.created`, `email_address.updated`, `email_address.deleted`, `email_domain.verification_changed`, `email_template.updated` |
| Email: inbound, thread match, loop protection, attachments, bounces, suppression | `email_message.received`, `email_message.matched`, `email_message.rejected`, `email_message.queued`, `email_message.sent`, `email_message.bounced`, `email_message.complained`, `email_message.failed`, `email_suppression.added`, `email_suppression.removed`, `file.upload_completed` |
| Outbound webhooks: create, edit, delete, rotate secret, enable/disable, include internal, test event, redeliver, auto-disable | `webhook.created`, `webhook.updated`, `webhook.deleted`, `webhook.secret_rotated`, `webhook.enabled`, `webhook.disabled`, `webhook.internal_access_changed`, `webhook.test_sent`, `webhook_delivery.redelivered`, `webhook.auto_disabled` |
| Delivery log, attempts, dead letter | `webhook_delivery.succeeded`, `webhook_delivery.failed`, `webhook_delivery.dead` |
| API keys: create, rotate, revoke, expiry | `api_key.created`, `api_key.rotated`, `api_key.revoked`, `api_key.expiring`, `api_key.expired` |
| Applications: create, edit, approve, authorise, revoke | `oauth_app.created`, `oauth_app.updated`, `oauth_app.deleted`, `oauth_app.approved`, `oauth_app.revoked`, `oauth_grant.authorized`, `oauth_grant.revoked`, `app_user.created`, `app_user.deleted` |
| MCP enable, allow-list | `mcp.settings_changed` |
| Intake sources (email, Slack/Teams intake, forms, API) | `intake_source.created`, `intake_source.updated`, `intake_source.deleted` |
| Rate-limit usage panel | read |

### 8.14 `ui/admin-data.md`
| Action | Event(s) |
|---|---|
| Import wizard: connect, scope, mapping, dry run, run, pause, resume, cancel, errors, retry | `import_job.created`, `import_job.started`, `import_job.dry_run_completed`, `import_job.progress`, `import_job.paused`, `import_job.resumed`, `import_job.completed`, `import_job.failed`, `import_job.canceled` |
| Rollback, incremental re-run, mapping presets | `import_job.rollback_started`, `import_job.rollback_completed`, `import_job.created` (incremental), `import_mapping_preset.saved` |
| Bypass gates on private path, imported items, Migrated label | `gate.bypassed`, `issue.created` (origin import) |
| Placeholder users | `member.placeholder_created`, `member.placeholder_claimed` |
| Sync connectors: create, edit, pause, resume, disable, delete | `sync_connector.created`, `sync_connector.updated`, `sync_connector.paused`, `sync_connector.resumed`, `sync_connector.disabled`, `sync_connector.deleted` |
| Sync traffic, conflicts, errors, health, unlink | `sync_event.received`, `sync_item.synced`, `sync_conflict.detected`, `sync_conflict.resolved`, `sync_error.queued`, `sync_error.retried`, `sync_error.skipped`, `sync_connector.lag_alert`, `sync_connector.drift_detected`, `sync_item.unlinked` |
| Export workspace, view, compat formats, scheduled; download | `export_job.requested`, `export_job.started`, `export_job.completed`, `export_job.failed`, `export_job.downloaded`, `export_job.expired`, `export_schedule.created`, `export_schedule.updated`, `export_schedule.deleted` |
| Audit log: search, CSV export, verify, SIEM sinks, anchors | `audit.exported`, `audit.verified`, `audit_anchor.written`, `audit_sink.created`, `audit_sink.updated`, `audit_sink.deleted`, `audit_sink.delivery_failed` |
| Retention policies, purge | `retention_policy.updated`, `retention.purge_completed`, `issue.purged` |
| Attachment text extraction (Phase 2) | `file.text_extracted` |
| Long-running admin jobs (progress, failure), licence and platform health | `job.progress`, `job.failed`, `license.expiring`, `system.partition_maintained`, `system.outbox_lag_alert`, `system.dlq_message_received`, `system.health_changed` |
| Translation providers, budget, test | `translation_provider.configured`, `translation_provider.tested`, `translation.completed`, `translation.failed` |
| Glossary: entries, import CSV, scopes, applied-terms tester | `glossary.created`, `glossary.updated`, `glossary.deleted`, `glossary_entry.created`, `glossary_entry.updated`, `glossary_entry.deleted`, `glossary_entry.imported` |
| Privacy toggle (disable external providers), usage | `setting.updated`, `usage.limit_reached` |

### 8.15 `ui/admin-sla.md`
| Action | Event(s) |
|---|---|
| Policy CRUD, targets per priority, pause rules, escalations, applicability | `sla_policy.created`, `sla_policy.updated`, `sla_policy.archived`, `status.updated` (pause flag) |
| Recalculate open tickets (preview count) | `sla_policy.recalculation_requested`, `issue_sla.due_changed`, `job.completed` |
| Calendars, holidays (ICS import) | `sla_calendar.created`, `sla_calendar.updated`, `sla_calendar.deleted`, `sla_holiday.added`, `sla_holiday.removed` |
| Engine: set, pause, resume, due change, met, at risk, escalate, breach | `issue_sla.set`, `issue_sla.paused`, `issue_sla.resumed`, `issue_sla.due_changed`, `issue_sla.met`, `issue_sla.at_risk`, `issue_sla.escalation_triggered`, `issue_sla.breached`, `issue_sla.stopped` |
| Agent/lead override (extend/stop/reset) | `issue_sla.overridden` |
| Reports and widgets | read (rollup `sla_stats` via `rollup.recomputed`) |

---

## 9. DECISIONS-NEEDED

Each decision lists options, the **recommended default (already used in this catalogue)** and the impact if wrong. None blocks work.

| ID | Question | Options | Recommended default | Impact if wrong |
|---|---|---|---|---|
| D-evt-1 | Where do durable event records live? | (a) the `outbox` row is the event record, with `issue_events` for issue history and `audit_log` for admin events, long-term via the analytics sink; (b) add a separate append-only `domain_events` table for every event | (a) outbox plus `issue_events`/`audit_log` (outbox rows kept 7 days after relay) | Without (b) there is no replay of non-issue events older than 7 days except from the analytics sink; adding `domain_events` later is additive (one more insert per event) |
| D-evt-2 | `sync_id` allocation | (a) per-workspace counter row updated inside the transaction (commit-ordered, serialises writers per workspace); (b) global sequence plus a "stable watermark" computed by readers (no serialisation, gaps and out-of-order commits handled by watermark logic) | **RESOLVED Nov 19 (S8): (a) counter row, allocated last, one id per chunk for bulk, no advisory lock; (b) kept as a measured escape hatch (1.4 rule 5)** | If one workspace sustains hundreds of writes/s the row becomes a hotspot (p99 263 ms at 200 tx/s measured); switch that workspace to (b) with a visibility horizon behind the same `last_sync_id` contract |
| D-evt-3 | Event granularity for issue changes | (a) fine-grained events plus one rollup `issue.updated`; (b) only the rollup with `changed[]` and `updated_from` | (a) | (b) simplifies emitters but makes notification/rule/SLA consumers parse diffs; (a) emits ~2-4x more outbox rows per edit |
| D-evt-4 | When do rules run? | (a) async after commit through `events-rules` (as `ui/issue-create.md`); (b) synchronously inside the originating transaction (as the first paragraph of 09-automation); (c) async by default with an opt-in `synchronous` flag for field-setting actions on create | (a); defaults that must be atomic (default assignee, SLA start, gates) are services, not rules | (b) gives atomicity but unbounded transaction time and lock contention; (a) means rule results appear a few hundred ms later and can race with fast user edits (mitigated by re-reading current state under the issue lock) |
| D-evt-5 | Suppression for imports and sync | (a) private fast-path imports suppress `notifications`, `rules`, `sla` and `webhooks` by default (job options can enable each); public-API-path imports behave like normal traffic; (b) never suppress | (a) | (b) floods users with notifications and fires rules on 100k historical tickets; (a) means imported open tickets get no SLA unless the job opts in |
| D-evt-6 | Queue ordering | (a) standard queues plus per-consumer version guards and group keys in Postgres mode; (b) SQS FIFO for sync-out and rules per issue | (a), FIFO only for audit/SIEM | (b) costs more (300 msg/s per group limits, 10 msg/s without batching in some regions) but removes the need for guards; wrong choice shows as out-of-order writes to Linear/Jira (mitigated by `entity_version` guard) |
| D-evt-7 | Audit write path | (a) in-transaction `audit_log` insert with hash chain (serialises on the chain head per workspace); (b) async single-writer FIFO consumer | (a), admin/security volume is low | (a) adds a row lock per audited mutation; (b) risks audit lag and a window where a committed change has no audit row |
| D-evt-8 | Extra webhook resource types beyond 12-api (Issue, Comment, Reaction, IssueLabel, Attachment, Project, ProjectUpdate, Document, Cycle, Customer, CustomerRequest, User, IssueSLA, OAuthApp + Release, Component, RuleRun, Member) | (a) add Worklog, IssueRelation, Milestone, KbArticle; (b) none | (a) | (b) integrators poll for relations/worklogs/milestones; (a) enlarges the contract surface (OpenAPI `ResourceType` enum) |
| D-evt-9 | Retention windows | outbox 7 days after relay, `change_log` 30 days (`/v1/sync` window), `issue_events` life of issue, `rule_runs` 90 days, `webhook_deliveries` 90 days (fixed), read `notifications` 60 days (setting `retention.notification_days`), `audit_log` per plan | as listed | Shorter `change_log` forces more full resyncs for offline clients; longer costs storage (about 100 bytes per changed entity per transaction) |
| D-evt-10 | Notification types beyond the inbox list | (a) add `access_request`, `project_update`, `view_match`, `reminder` plus customer `ticket_reply`, `ticket_status`, `ticket_survey`, `release_notes`; (b) fold them into `system_notice`/`reply` | (a) | (b) loses per-type preference control; (a) adds preference rows and translations |
| D-evt-11 | Are SLA events ever customer-visible? | (a) internal only; (b) expose due time/state to customers via a field config | (a) | (b) needs an SLA projection in `P-ISSUE` and a customer-facing breach notion |
| D-evt-12 | Realtime source in Lambda-only mode | (a) `stream` Lambda tails `change_log` with 1 s polling while at least one SSE client is connected, clients reconnect with `Last-Event-ID` at the Function URL time limit; (b) SNS/SQS fan-out to a connection registry; (c) client polling only | (a) in Lambda mode, `LISTEN/NOTIFY` in container mode | (a) adds up to ~1 s latency and one polling query per open workspace stream; (b) adds infra; (c) is the fallback (`/v1/events/poll`) and is always available |
| D-evt-13 | Payload size policy | (a) rich text as `{text}` truncated to 16 KB, envelope capped at 200 KB, spill to S3 `payload_ref`; (b) always store references only | (a) | (b) makes every consumer do extra reads; (a) truncated text in webhooks means integrators must call the API for full bodies |
| D-evt-14 | Default webhook audience classes | (a) Class A (Issue, Comment, Attachment, Worklog, Reaction, IssueRelation) projected to customer-safe shape unless `include_internal`; Class B delivered in full except permission-gated fields; (b) project everything including Class B | (a) | 12-api says "payloads exclude internal comments and customer-hidden fields by default"; (b) would leave Project/Cycle/Customer/RuleRun webhooks empty; (a) relies on the admin-only creation of webhooks as the control for Class B |
| D-evt-15 | Whether rule runs and fine-grained history events are sent to the analytics sink in full | (a) all events marked `AN`; (b) sampled, aggregates only | (a) | (b) saves cost at 10M events per workspace but blocks later ClickHouse/DuckDB drill-down |
| D-evt-16 | Rule engine event for CSAT and SLA customer-facing triggers | (a) no rule triggers for `csat_response.submitted`; low scores notify the support lead through `system_notice`; (b) add a `csat_response` trigger | (a) | (b) lets admins automate follow-ups but extends the trigger registry beyond `ui/admin-automation.md` |

---

## Requests to other domains
| Domain file | Table / column | Type | Reason |
|---|---|---|---|
| `06-automation-integrations-platform.md` | `outbox(id, workspace_id?, sync_id, seq, type, entity_type, entity_id, ordering_key, topics text[], envelope jsonb, payload_ref, idempotency_key, created_at, relayed_at, attempts, next_attempt_at)` with unique `(workspace_id, idempotency_key)`, **daily** range partitions on `created_at`, partial index on `relayed_at IS NULL` | table | section 1.2; outbox is high-churn so it is partitioned daily and dropped, not deleted row by row |
| `06-automation-integrations-platform.md` | `workspace_sync(workspace_id pk, last_sync_id bigint)`, `change_log(workspace_id, sync_id, seq, entity_type, entity_id, action, scope jsonb, audience jsonb, created_at)` monthly partitions, 30-day retention | tables | sections 1.4 and 4.4 |
| `06-...` | `consumer_inbox(consumer, event_id, processed_at)` or per-consumer unique constraints named in section 1.5 | table | idempotency |
| `06-...` | `jobs(queue, workspace_id, kind, payload, run_at, group_key, attempts, state, locked_by, locked_until, idempotency_key)` | table | Postgres queue adapter, section 5.2 |
| `01-identity-access.md` | `members.guest_expires_at`, `role_assignments.expires_at`, `elevations.granted_until`, `invitations.expires_at`, `api_keys.expires_at`, `access_requests.expires_at` indexed for ticks | columns | section 6 `tick-expiry` |
| `02-issues-core.md` | `issue_events` must store `type` (this catalogue's names), `payload jsonb`, `updated_from jsonb`, `actor_type/actor_id`, `origin jsonb`, `chain_id`, `sync_id`, `seq` | columns | issue history and analytics replication (R10.4) |
| `05-service-desk.md` | `issue_sla.next_check_at timestamptz` with partial index (active, unpaused); `rule_delays.resume_at`, `rules.next_fire_at`, `notifications.snoozed_until` indexed | columns | timers use tick + due column pattern |
| `03-workflow-fields-config.md` | `config_versions.id` exposed as the `cfg` reference in the envelope; effective field config cached by `cfg` | column | customer projection determinism (R3) |
