# Addendum F25: events added by `features/F25-billing-plans-instance-admin.md`

Same table format and rules as `catalogs/addenda/06-events.md` (internal visibility, no webhook, one outbox row in the business transaction, never carries secrets or full voucher codes).

## F25.1 New events (5), emitter `billing` unless noted
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `license.rejected` | upload or boot verification fails (`instance.license.manage`); `licensing` | `reason enum(bad_format,bad_signature,unknown_key,revoked,not_yet_valid,expired,instance_mismatch,older_than_active), file_sha256 str, kid str?`; `workspace_id` null | I (instance audit) | — | — | AU SIEM | N · N · AL |
| `license.grace_started` | `valid_until` passed, grace begins (daily `license.verify`); `licensing` | `license_id str, valid_until ts, grace_until ts`; `workspace_id` null | I | — | NT: system_notice (owners of every workspace) | AU | T · N · OB (IK `license.grace_started:{license_id}`) |
| `license.expired` | grace ended, entitlements fall back to Free limits; `licensing` | `license_id str, grace_until ts` ; `workspace_id` null (a `plan.changed source=license` is emitted per workspace) | I | — | NT: system_notice (owners) | AU | T · N · OB (IK `license.expired:{license_id}`) |
| `plan.downgrade_applied` | job `billing.apply_downgrade` finished after a plan fall-back | `from_plan str, to_plan str, over_limits [{key str, limit int?, used int}], paused_features str[], over_limit_since ts?` | I | — | NT: system_notice (owners, admins) | AU | V · W · AL (IK `plan.downgrade_applied:{workspace_id}:{effective_at_epoch_s}`) |
| `usage.seat_limit_blocked` | licensed pool full: invite/unsuspend refused; `billing` | `licence_seats int, seats_used num, attempted_member_type enum(internal,customer,guest), blocked_action enum(invite,unsuspend,claim)` | I | — | NT: system_notice (admins, once per day) | AN | T · W · OB (IK `usage.seat_limit_blocked:{workspace_id}:{day}`) |

## F25.2 Changes to existing catalogue rows (requests to the catalogue owners)
| Event | Change |
|---|---|
| `usage.limit_warning`, `usage.limit_reached`, `usage.limit_cleared` | extend payload enum `resource` with `issues` (metric `issues_active`) and `teams` (metric `teams_active`); no other change |
| `plan.changed` | `source` enum gains `trial` and `grace_expired` (currently `billing,licence,admin`); `licence` spelling kept as in the catalogue |
| `entitlement.changed` | payload gains optional `affected_workspaces int` when emitted by a plan-matrix edit (one event per workspace is still written to the outbox by batch job, throttled 500 per second) |

## F25.3 Events consumed (no new rows)
`member.joined|suspended|unsuspended|removed|type_changed|placeholder_claimed` (01), `issue.created|archived|restored|deleted|moved` (02), `team.created|archived|deleted` (01), `file.created|deleted` (02).
