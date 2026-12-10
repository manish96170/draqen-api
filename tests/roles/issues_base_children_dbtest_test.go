//go:build dbtest

package roles

import (
	"testing"

	"github.com/google/uuid"
)

// val runs a query that returns one value as text.
func TestIssuesCommentAttachmentWorklogGuards(t *testing.T) {
	e := setup(t)
	e.issuesFixtureRows(t)
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	is1, cm1, cm2, u1 := iq(wsA, "is1"), iq(wsA, "cm1"), iq(wsA, "cm2"), iq(wsA, "u1")
	if got := val(t, tx, `SELECT (exposed_at IS NOT NULL)::text FROM comments WHERE id = $1`, cm1); got != "true" {
		t.Errorf("an external comment is exposed on create: %s", got)
	}
	// a reply takes the visibility of its root and must have a root parent of the same issue
	reply := uuid.New()
	must(t, tx, `INSERT INTO comments (id, workspace_id, issue_id, parent_comment_id, author_id, visibility, body_json, body_text) VALUES ($1, $2, $3, $4, $5, 'external', '{}', 'r')`, reply, wsA, is1, cm2, u1)
	if got := val(t, tx, `SELECT visibility FROM comments WHERE id = $1`, reply); got != "internal" {
		t.Errorf("reply of an internal root: %s", got)
	}
	if _, st := try(tx, `INSERT INTO comments (id, workspace_id, issue_id, parent_comment_id, author_id, visibility, body_json, body_text) VALUES (gen_random_uuid(), $1, $2, $3, $4, 'internal', '{}', 'rr')`, wsA, is1, reply, u1); st != "23514" {
		t.Errorf("a reply to a reply: %q", st)
	}
	if _, st := try(tx, `INSERT INTO comments (id, workspace_id, issue_id, parent_comment_id, author_id, visibility, body_json, body_text) VALUES (gen_random_uuid(), $1, $2, $3, $4, 'internal', '{}', 'rr')`, wsA, iq(wsA, "is3"), cm2, u1); st != "23514" {
		t.Errorf("a reply across issues: %q", st)
	}
	// an exposed comment cannot go back to internal without the override; internal to external sets exposed_at
	if _, st := try(tx, `UPDATE comments SET visibility = 'internal' WHERE id = $1`, cm1); st != "42501" {
		t.Errorf("exposed comment made internal: %q", st)
	}
	must(t, tx, `SELECT set_config('app.visibility_override', 'on', true)`)
	if n, st := try(tx, `UPDATE comments SET visibility = 'internal' WHERE id = $1`, cm1); n != 1 {
		t.Errorf("the override: %d %q", n, st)
	}
	must(t, tx, `SELECT set_config('app.visibility_override', '', true)`)
	must(t, tx, `UPDATE comments SET visibility = 'external' WHERE id = $1`, cm2)
	if got := val(t, tx, `SELECT (exposed_at IS NOT NULL)::text FROM comments WHERE id = $1`, cm2); got != "true" {
		t.Errorf("internal to external: %s", got)
	}
}

func TestIssuesStatsCounters(t *testing.T) {
	e := setup(t)
	e.issuesFixtureRows(t)
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	is1, cm2, u1 := iq(wsA, "is1"), iq(wsA, "cm2"), iq(wsA, "u1")
	_ = u1
	if got := val(t, tx, `SELECT comment_count::text || '/' || external_comment_count || '/' || attachment_count || '/' || customer_attachment_count || '/' || time_spent_s FROM issue_stats WHERE issue_id = $1`, is1); got != "2/1/2/1/900" {
		t.Errorf("counters: %s, want 2/1/2/1/900", got)
	}
	must(t, tx, `UPDATE comments SET deleted_at = now() WHERE id = $1`, cm2)
	must(t, tx, `UPDATE attachments SET deleted_at = now() WHERE id = $1`, iq(wsA, "at1"))
	must(t, tx, `DELETE FROM worklogs WHERE id = $1`, iq(wsA, "wl2"))
	if got := val(t, tx, `SELECT comment_count::text || '/' || external_comment_count || '/' || attachment_count || '/' || customer_attachment_count || '/' || time_spent_s FROM issue_stats WHERE issue_id = $1`, is1); got != "1/1/1/0/600" {
		t.Errorf("counters after a soft delete, a delete and a worklog removal: %s, want 1/1/1/0/600", got)
	}
}

func TestIssuesAttachmentWorklogDraftGuards(t *testing.T) {
	e := setup(t)
	e.issuesFixtureRows(t)
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	is1, cm2, u1 := iq(wsA, "is1"), iq(wsA, "cm2"), iq(wsA, "u1")
	// an attachment of a comment follows the comment visibility
	must(t, tx, `UPDATE comments SET visibility = 'external' WHERE id = $1`, cm2)
	at := uuid.New()
	must(t, tx, `INSERT INTO attachments (id, workspace_id, issue_id, comment_id, file_id, visibility) VALUES ($1, $2, $3, $4, $5, 'customer')`, at, wsA, is1, cm2, iq(wsA, "f1"))
	if got := val(t, tx, `SELECT visibility FROM attachments WHERE id = $1`, at); got != "customer" {
		t.Errorf("attachment of an external comment: %s", got)
	}
	if _, st := try(tx, `INSERT INTO attachments (id, workspace_id, issue_id, kind, url) VALUES (gen_random_uuid(), $1, $2, 'link', 'ftp://x')`, wsA, is1); st != "23514" {
		t.Errorf("a link that is not http(s): %q", st)
	}
	if _, st := try(tx, `INSERT INTO attachments (id, workspace_id, issue_id, kind) VALUES (gen_random_uuid(), $1, $2, 'file')`, wsA, is1); st != "23514" {
		t.Errorf("a file attachment without file: %q", st)
	}
	// worklog day guard
	if _, st := try(tx, `INSERT INTO worklogs (id, workspace_id, issue_id, user_id, started_on, seconds) VALUES (gen_random_uuid(), $1, $2, $3, current_date - 5, 60)`, wsA, is1, u1); st != "23514" {
		t.Errorf("started_on five days away: %q", st)
	}
	if _, st := try(tx, `INSERT INTO worklogs (id, workspace_id, issue_id, user_id, started_on, seconds) VALUES (gen_random_uuid(), $1, $2, $3, current_date, 0)`, wsA, is1, u1); st != "23514" {
		t.Errorf("zero seconds: %q", st)
	}
	// drafts live 30 days from the last update
	must(t, tx, `UPDATE issue_drafts SET expires_at = now() + interval '1 day' WHERE id = $1`, iq(wsA, "dr1"))
	if got := val(t, tx, `SELECT (expires_at > now() + interval '29 days')::text FROM issue_drafts WHERE id = $1`, iq(wsA, "dr1")); got != "true" {
		t.Errorf("draft expiry extended on update: %s", got)
	}
	// immutable keys
	if _, st := try(tx, `UPDATE issue_types SET key = 'other' WHERE id = $1`, iq(wsA, "it1")); st != "42501" && st != "23514" {
		t.Errorf("issue type key update: %q", st)
	}
}
