# Addendum F29: events added by `features/F29-code-reviews.md`

Same table format as `catalogs/events.md` section 3.19 (domain `integrations`; emitter module `reviews`, a Go package under `internal/reviews`). Everything else F29 emits or consumes already exists (`git_pr.*`, `git_link.*`, `external_account.linked|unlinked`, `git_repo.*`, `setting.updated`). No event carries file content, diff text or comment bodies; `excerpt` fields are <= 140 characters of plain text without code fences. None of these events is an outgoing webhook resource (PR state already reaches webhooks as `Attachment` kind git through F20).

| Event | Trigger · emitter | Payload extras · `updated_from` | Vis | WH | NT · RL | Other | Keys |
|---|---|---|---|---|---|---|---|
| `review_pr.synced` | PR mirror row created or materially changed after a provider event or resync; `reviews` | `pr_id, repo_link_id, team_id, project_id?, number int, provider enum(github,gitlab,bitbucket,bitbucket_server), state enum(open,merged,closed), changed str[] enum(state,draft,title,head,review_state,checks,size,labels,reviewers,risk,stack,preview,merge_state)` · `{changed}` | I | — | — | RT | X · E · OB |
| `review_pr.review_requested` | a review is requested of a user, directly or through a provider team of <= `reviews.team_request_max_members` members; `reviews` | `pr_id, number int, repo str, requester_external str, recipients uuid[], via_team str?, is_rerequest bool` | I | — | NT: review_request | RT | X · E · OB |
| `review_activity.received` | someone else comments, mentions or submits a review on a PR the recipient authors or reviews (provider webhook through the F20 sink); `reviews` | `pr_id, number int, kind enum(comment,reply,review,mention), review enum(approved,changes_requested,commented)?, actor_external str, actor_is_bot bool, recipients uuid[], excerpt str?` | I | — | NT: review_activity | RT | X · E · OB |
| `review_checks.alerted` | checks fail on a PR, or the PR is removed from the merge queue; `reviews` | `pr_id, number int, kind enum(checks_failed,removed_from_queue), head_sha str, recipients uuid[], failed_checks str[]` | I | — | NT: review_checks | RT | X · E · OB |
| `review.submitted` | a user submits approve, request changes or comment from Draqen (`POST /v1/reviews/{id}/submit`); `reviews` | `pr_id, number int, event enum(approve,request_changes,comment), head_sha str, inline_comment_count int, provider_review_id str, auto_converted_from_draft bool` | I | — | — | AN RT | N · E · OB |
| `review_comment.created` | thread, reply or conversation comment posted from Draqen; `reviews` | `pr_id, thread_id str, comment_id str, kind enum(inline,reply,conversation), path_hash str?, on_behalf_of str?` (no path text, no body) | I | — | — | AN RT | N · E · OB |
| `review_comment.updated` | own comment edited from Draqen; `reviews` | `pr_id, thread_id str, comment_id str` | I | — | — | RT | N · E · OB |
| `review_comment.deleted` | own comment deleted from Draqen; `reviews` | `pr_id, thread_id str, comment_id str` | I | — | — | RT | N · E · OB |
| `review_thread.resolution_changed` | thread resolved or unresolved from Draqen; `reviews` | `pr_id, thread_id str, resolved bool` | I | — | — | RT | N · E · OB |
| `review_pr.merge_requested` | merge, queue entry or auto-merge started from Draqen (the final `git_pr.merged` still comes from the provider webhook); `reviews` | `pr_id, number int, method enum(squash,rebase,merge), mode enum(now,queue,auto), outcome enum(merged,queued,auto_enabled,stack_merging), stack_members_affected int, expected_head_sha str` | I | — | — | AN RT | N · E · OB |
| `review_pr.labels_changed` | provider labels changed from Draqen; `reviews` | `pr_id, added str[], removed str[]` | I | — | — | RT | N · E · OB |
| `review_pr.draft_converted` | draft converted to ready (manual, or job `reviews.auto_ready` for users with auto-convert); `reviews` | `pr_id, number int, source enum(user,auto_convert), trigger enum(manual,review_requested,approved)` | I | — | — | RT | N · E · OB |
| `review_pr.risk_updated` | a valid trusted `riskScore` extension block changed the PR risk (or the AI scorer wrote one); `reviews` | `pr_id, level int, previous_level int?, reporter str, area_count int, stale bool` · `{level}` | I | — | RL: git_pr_event (pr_event=risk_changed, after F18 request R4) | AN RT | X · E · OB |
| `review_pr.stack_changed` | a PR joins, leaves or reorders a stack; `reviews` | `pr_id, stack_id uuid?, position int?, size int?, kind enum(native,inferred)?` | I | — | — | RT | N · E · OB |
| `review_snooze.set` | a user snoozes a review; `reviews` | `pr_id, user_id, mode enum(time,until_comment,until_rereview), until ts?` | I | — | — | RT | N · U · OB |
| `review_snooze.cleared` | a snooze ends; `reviews` | `pr_id, user_id, reason enum(user,expired,new_comment,rereview,pr_closed)` | I | — | — | RT | N · U · OB |
| `review_prefs.updated` | a user saves review preferences; `reviews` | `user_id, changed str[]` · `{changed}` | I | — | — | RT | V · U · OB |
| `review_guide.requested` | guide generation requested (user or auto); `reviews` | `pr_id, head_sha str, trigger enum(user,auto), repo_link_id` | I | — | — | AN | N · E · OB |
| `review_guide.generated` | guide ready; `reviews` | `pr_id, head_sha str, model_id str, sections int, input_tokens int, output_tokens int, duration_ms int` | I | — | — | AN RT | N · E · OB |
| `review_guide.failed` | guide failed or was skipped; `reviews` | `pr_id, head_sha str, error_code enum(quota,too_large,provider_error,not_allowed)` | I | — | — | AN | N · E · OB |
| `review_code_access.changed` | an admin enables or disables code access for a repository, or changes the AI consent; `reviews` | `repo_link_id, full_name str, code_access_enabled bool, ai_allowed bool` · `{code_access_enabled, ai_allowed}` | I | — | NT: system_notice (admins, when disabled) | AU AN | V · E · AL |
| `review_cache.changed` | shared token cache enabled, disabled, TTL changed or purged; `reviews` | `enabled bool, ttl_s int, action enum(enabled,disabled,ttl_changed,purged), purged_objects int?` · `{enabled, ttl_s}` | I | — | NT: system_notice (admins) | AU | V · W · AL |
| `review_mode.changed` | the recompute job applied a new `reviews.mode` to a scope; `reviews` | `scope_type enum(workspace,team,project), scope_id uuid?, from enum(off,list,full,full_ai), to enum(off,list,full,full_ai), affected_pr_count int, reason enum(setting,plan_change,link_change)` | I | — | — | AU | N · W · AL |
| `review_diff.viewed` | first diff read of a PR by a user per day (mode `sampled`) or every file read (mode `all`, Enterprise); `reviews` | `pr_id, repo_link_id, user_id, file_count int, source enum(user_token,shared_cache), sampled bool` (no paths, no content) | I | — | — | AU | N · U · AL |
| `review_access.denied` | the code-access guard refused a request (rate limited to one per user and PR per minute); `reviews` | `pr_id?, user_id, reason enum(mode,code_access,permission,account_not_linked,account_needs_reauth,provider_forbidden,plan), op str` | I | — | — | AU | N · U · AL |

## Amendments to existing events
| Event | Field | Added value | Why |
|---|---|---|---|
| `setting.updated.scope_type` | `scope_type` | `project` | F29: `reviews.mode` and `reviews.guides.*` are overridable at project scope (03 `setting_defs.scopes` allows `project`; the catalogue enum listed only workspace, team, role) |
| `setting.locked.scope_type` | `scope_type` | `project` | same keys can be locked from a higher scope |
| `setting.unlocked.scope_type` | `scope_type` | `project` | same |
