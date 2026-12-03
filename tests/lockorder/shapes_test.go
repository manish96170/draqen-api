//go:build dbtest

package lockorder

import (
	"context"
	"sort"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/syncid"
)

// params of one transaction: uid is unique per transaction (new row ids), n varies the teams and issues touched.
type params struct {
	uid, n int64
}

func (p params) teams() (lo, hi int) {
	a, b := int(1+p.n%3), int(1+(p.n+1)%3)
	if a > b {
		a, b = b, a
	}
	return a, b
}

type step struct {
	class syncid.Class
	sql   string
	args  func(params) []any
}

func (s step) run(ctx context.Context, tx pgx.Tx, p params) error {
	var a []any
	if s.args != nil {
		a = s.args(p)
	}
	_, err := tx.Exec(ctx, s.sql, a...)
	return err
}

type shape struct {
	name  string
	steps []step
	lead  bool // allocates its sync id without waiting for the peer, and the peer waits until it holds it (self-test only)
}

func (s shape) classes() []syncid.Class {
	cs := make([]syncid.Class, len(s.steps))
	for i, st := range s.steps {
		cs[i] = st.class
	}
	return cs
}

// legal reports the first adjacent pair of statements the lock-order contract (syncid.Violates) forbids.
func legal(cs []syncid.Class) (bool, int) {
	for i := 1; i < len(cs); i++ {
		for j := 0; j < i; j++ {
			if syncid.Violates(cs[j], cs[i]) {
				return false, i
			}
		}
	}
	return true, -1
}

func lo(p params) []any    { l, _ := p.teams(); return []any{l} }
func hi(p params) []any    { _, h := p.teams(); return []any{h} }
func issue(p params) []any { return []any{1 + p.n%9} }
func uid(p params) []any   { return []any{p.uid} }
func uidLo(p params) []any { l, _ := p.teams(); return []any{p.uid, l} }
func ids(p params) []any {
	s := []int64{1 + p.n%9, 1 + (p.n+4)%9, 1 + (p.n+7)%9}
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return []any{s}
}

var (
	status  = step{syncid.ClassStatus, "SELECT 1 FROM lo_statuses WHERE id = 1 FOR KEY SHARE", nil}
	counter = func(a func(params) []any) step {
		return step{syncid.ClassTeamCounter, "UPDATE lo_team_counters SET n = n + 1 WHERE team_id = $1", a}
	}
	auditW       = step{syncid.ClassAudit, "SELECT audit.write('lockorder.test', 'log', 'success', 'issue', gen_random_uuid(), '{}'::jsonb)", nil}
	rolesEpoch   = step{syncid.ClassEpoch, "INSERT INTO authz_epochs (workspace_id, subject_id) VALUES (current_setting('app.workspace_id')::uuid, '00000000-0000-0000-0000-000000000000'::uuid) ON CONFLICT (workspace_id, subject_id) DO UPDATE SET authz_epoch = authz_epochs.authz_epoch + 1", nil}
	subjectEpoch = step{syncid.ClassEpoch, "INSERT INTO authz_epochs (workspace_id, subject_id) SELECT current_setting('app.workspace_id')::uuid, t.u FROM unnest(ARRAY['00000000-0000-0000-0000-000000000001'::uuid]) AS t(u) ORDER BY t.u ON CONFLICT (workspace_id, subject_id) DO UPDATE SET authz_epoch = authz_epochs.authz_epoch + 1", nil}
	syncID       = step{syncid.ClassSync, "SELECT ops.next_sync_id(1)", nil}
	after        = step{syncid.ClassInsertAfter, "INSERT INTO lo_history (workspace_id, sync_id, kind) SELECT current_setting('app.workspace_id')::uuid, 1, 'h'", nil}
)

var shapes = []shape{
	{name: "create", steps: []step{status, counter(lo), {syncid.ClassIssueRow, "INSERT INTO lo_issues (id, team_id, status_id, workspace_id) VALUES ($1, $2, 1, current_setting('app.workspace_id')::uuid)", uidLo}, auditW, syncID, after}},
	{name: "move", steps: []step{status, counter(lo), counter(hi), {syncid.ClassIssueRow, "SELECT 1 FROM lo_issues WHERE id = $1 FOR UPDATE", issue}, auditW, syncID, after}},
	{name: "bulk-status", steps: []step{status, {syncid.ClassIssueRow, "SELECT id FROM lo_issues WHERE id = ANY($1) ORDER BY id FOR UPDATE", ids}, auditW, syncID, after}},
	{name: "comment", steps: []step{{syncid.ClassIssueRow, "SELECT 1 FROM lo_issues WHERE id = $1 FOR NO KEY UPDATE", issue}, {syncid.ClassDomain, "INSERT INTO lo_comments (id, issue_id, workspace_id) VALUES ($1, 1, current_setting('app.workspace_id')::uuid)", uid}, syncID, after}},
	{name: "access-change", steps: []step{{syncid.ClassDomain, "INSERT INTO lo_acl (id, workspace_id) VALUES ($1, current_setting('app.workspace_id')::uuid)", uid}, auditW, rolesEpoch, subjectEpoch, syncID, after}},
	{name: "publish", steps: []step{{syncid.ClassConfig, "SELECT 1 FROM lo_config_drafts WHERE id = 1 FOR UPDATE", nil}, {syncid.ClassConfig, "UPDATE lo_config_epochs SET epoch = epoch + 1", nil}, auditW, syncID, after}},
}

// wrongOrder is the deliberately wrong fixture: it allocates the sync id (step 8) before the team counter (step 3), the reverse of create.
var wrongOrder = shape{name: "create-wrong-order", lead: true, steps: []step{status, syncID, counter(lo), {syncid.ClassIssueRow, "INSERT INTO lo_issues (id, team_id, status_id, workspace_id) VALUES ($1, $2, 1, current_setting('app.workspace_id')::uuid)", uidLo}, after}}
