# Addendum F02: events added by `features/F02-members-roles-access.md`

Same table format and legend as `catalogs/addenda/01-events.md` (module `identity`, visibility internal, store `AL` with audit row `AU` in the transaction).

## A. New events
| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `member.approval_denied` | staff or customer admin denies a `pending` (domain-join approval) membership | `user_id uuid, decided_by uuid, reason str?, member_type enum(internal,customer)` | I | Member/remove | NT: system_notice (requester, only when reason given) | CI AU | V · W · AL |
| `seat.limit_reached` | an activation path (invite accept, unsuspend, approve, auto-join, claim) failed `seats.Check` | `cause enum(invitation_accept,unsuspend,approve,auto_join,claim), member_type enum(internal,customer,guest), seats_used number, seats_limit int, user_id uuid?` | I | — | NT: system_notice (owners and admins, at most once per 24 h per workspace) | AU | N · W · AL |
| `access_review.item_decided` | reviewer sets keep/revoke/flag on an item (revoke also performs the action, which emits its own event) | `review_id uuid, item_id uuid, kind str, decision enum(keep,revoke,flag), user_id uuid?, applied bool` | I | — | — | AU | V · W · AL |

## B. Payload deltas on existing events
| Event | Delta |
|---|---|
| `member.guest_expiring` | add `member_type enum(guest,customer,internal)` (also used for contractor memberships with `expires_at`; warnings at 7 and 1 days; idempotency key `member.guest_expiring:<member_id>:<days>`) |
| `authz.invalidated` | `user_ids` omitted when more than 100 users are affected (clients refetch `/v1/me/permissions`); idempotency key `authz:<workspace_id>:<new_authz_version>`; exactly one per transaction |
| `invitation.created` | `role_ids` carries the single base role id (`[role_id]`); add `batch_id uuid?` and `shares [{issue_id, level}]?` |
| `member.joined` | `source` also set to `auto_join` when an admin or customer admin approves a pending membership |
| `view_as.ended` | `cause enum(user,expired,killed)` added |

## C. JSON Schema fragments
```json
{"$id":"member.approval_denied","type":"object","required":["user_id","decided_by","member_type"],
 "properties":{"user_id":{"type":"string","format":"uuid"},"decided_by":{"type":"string","format":"uuid"},
  "reason":{"type":"string","maxLength":500},"member_type":{"enum":["internal","customer"]}}}
{"$id":"seat.limit_reached","type":"object","required":["cause","member_type","seats_used","seats_limit"],
 "properties":{"cause":{"enum":["invitation_accept","unsuspend","approve","auto_join","claim"]},
  "member_type":{"enum":["internal","customer","guest"]},"seats_used":{"type":"number"},"seats_limit":{"type":"integer"},
  "user_id":{"type":"string","format":"uuid"}}}
{"$id":"access_review.item_decided","type":"object","required":["review_id","item_id","kind","decision","applied"],
 "properties":{"review_id":{"type":"string","format":"uuid"},"item_id":{"type":"string","format":"uuid"},"kind":{"type":"string"},
  "decision":{"enum":["keep","revoke","flag"]},"user_id":{"type":"string","format":"uuid"},"applied":{"type":"boolean"}}}
```
