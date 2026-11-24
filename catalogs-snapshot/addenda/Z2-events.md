# Addendum Z2: events added by the jobs-and-schedulers gap resolution (Nov 18)

Source: `jobs-and-schedulers.md` section 11 (G11), `data-model/06` 28.13.6 and `features/F27` 4.3 (Jobs API). Same table format as `Z1-events.md`: internal visibility, no webhook, instance-level (`workspace_id` null in the envelope except where a target workspace is named), one outbox row written in the same transaction as the `instance_audit_log` row, never carry payloads of jobs, secrets or personal data. Emitter module `platform`. Actor is always an instance admin (`instance.settings.manage`, 28.13.6) and `reason` (>= 10 chars) is mandatory on every action.

## Z2.1 Admin Jobs page actions (9), emitter `platform`
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `job.run_requested` | "Run now" on the Jobs page, `POST /v1/instance/jobs/run` or `dq job run <kind>`; `platform` | `kind str, target_workspace_id uuid?, dry_run bool, estimate_of uuid?, job_id uuid, actor_user_id uuid, reason str, source enum(page,api,cli)` (no payload body, only `payload_sha256 str?`) | I (instance audit) | — | — | AU SIEM | N · N · AL |
| `job.retried` | a `failed`/`dead` job re-queued from the Jobs page (`POST /v1/instance/jobs/{id}/retry`); `platform` | `job_id uuid, kind str, previous_state enum(failed,dead), previous_attempts int, actor_user_id uuid, reason str` | I (instance audit) | — | — | AU SIEM | N · N · AL |
| `job.canceled` | a queued or running job canceled from the Jobs page; `platform` | `job_id uuid, kind str, previous_state enum(queued,running), actor_user_id uuid, reason str` | I (instance audit) | — | — | AU SIEM | N · N · AL |
| `job_kind.toggled` | a job kind enabled or disabled through `jobs.kind.<kind>.enabled`; `platform` | `kind str, enabled bool, actor_user_id uuid, reason str` | I (instance audit) | — | NT: system_notice (other instance admins) | AU SIEM | N · N · AL |
| `queue.paused` | a queue paused (event source mapping disabled on AWS, claim skipped in Postgres mode); `platform` | `queue str, mode enum(esm_disabled,claim_skipped), actor_user_id uuid, reason str` | I (instance audit) | — | NT: system_notice (other instance admins) | AU SIEM | N · N · AL |
| `queue.resumed` | a paused queue resumed; `platform` | `queue str, paused_for_s int, actor_user_id uuid, reason str` | I (instance audit) | — | — | AU SIEM | N · N · AL |
| `queue.redriven` | messages moved from a DLQ back to its source queue (`POST /v1/instance/queues/{name}/redrive`); `platform` | `queue str, requested int, moved int, actor_user_id uuid, reason str` | I (instance audit) | — | — | AU SIEM | N · N · AL |
| `tick.toggled` | a scheduler tick enabled or disabled through `jobs.tick.<tick>.enabled`; `platform` | `tick str, enabled bool, actor_user_id uuid, reason str` | I (instance audit) | — | NT: system_notice (other instance admins) | AU SIEM | N · N · AL |
| `tick.run_requested` | a tick executed once on demand (`POST /v1/instance/ticks/{name}/run`, `dq tick run <name> --due <ts>`); `platform` | `tick str, due_at ts?, actor_user_id uuid, reason str, outcome enum(ok,failed,skipped)` | I (instance audit) | — | — | AU SIEM | N · N · AL |

## Z2.2 Amendments to existing events
| Event | Field | Added value | Why |
|---|---|---|---|
| `system.dlq_message_received` | queue | any of the 22 queue names (23 with `events-audit-siem.fifo`) or `scheduler` | the scheduler DLQ `dq-<stage>-scheduler-dlq` also raises the event (F27 12.4 alarm 14); `adapter` stays `sqs` for it |
