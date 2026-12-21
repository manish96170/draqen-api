//go:build dbtest

package cycles_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

const issueSeed = `
SELECT set_config('app.workspace_id', ':WS:', false);
INSERT INTO issue_types (id, workspace_id, key, name, plural_name) VALUES (':IT:', ':WS:', 'bug', '{"en": "Bug"}', '{"en": "Bugs"}');
INSERT INTO workflows (id, workspace_id, name_i18n, name_default, seed_key) VALUES (':WF:', ':WS:', '{"en": "Software"}', 'Software', 'software');
INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, is_default, sort_key) VALUES
  (':S1:', ':WS:', ':WF:', '{"en": "Backlog"}', 'Backlog', 'backlog', true, 'a'), (':S2:', ':WS:', ':WF:', '{"en": "Started"}', 'Started', 'started', false, 'b'),
  (':S3:', ':WS:', ':WF:', '{"en": "Done"}', 'Done', 'completed', false, 'c');
INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id) VALUES (':WS:', ':T:', ':IT:', ':WF:');
`

var issueSeq int

func (r *rig) seedIssues(t *testing.T) {
	t.Helper()
	rep := strings.NewReplacer(":WS:", r.ws.String(), ":T:", r.team.String(), ":IT:", id(r.tag+"it").String(), ":WF:", id(r.tag+"wf").String(),
		":S1:", id(r.tag+"s1").String(), ":S2:", id(r.tag+"s2").String(), ":S3:", id(r.tag+"s3").String())
	r.tdb.OwnerExec(t, rep.Replace(issueSeed))
}

// service builds the real service over the real store on the rig; actor is the caller (the zero user is a system actor).
func (r *rig) service(t *testing.T) (*cycles.Cycles, *rec) {
	t.Helper()
	ev := &rec{}
	svc, err := cycles.New(r.h, r.store, ev, &testkit.Authorizer{}, &testkit.Composer{}, &policy{})
	if err != nil {
		t.Fatal(err)
	}
	return svc, ev
}

func (r *rig) actorCtx() context.Context {
	return reqctx.WithActor(r.ctx, reqctx.Actor{WorkspaceID: r.ws, MemberType: "internal", ActorType: "system"})
}

func (r *rig) create(ctx context.Context, svc *cycles.Cycles, team uuid.UUID, startDay, lenDays int) (cycles.Cycle, error) {
	var res cycles.Result
	err := r.h.WithTx(ctx, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) (err error) {
		res, err = svc.Create(ctx, tx, cycles.CreateInput{TeamID: team, StartsAt: dd(startDay), EndsAt: dd(startDay + lenDays)})
		return err
	})
	return res.Cycle, err
}

// issue inserts one issue of the team in the cycle (nil: none) with the status category and estimate.
func (r *rig) issue(t *testing.T, tag string, cycle *uuid.UUID, category string, est float64) {
	t.Helper()
	issueSeq++
	c := "NULL"
	if cycle != nil {
		c = "'" + cycle.String() + "'"
	}
	st := map[string]string{"backlog": "s1", "started": "s2", "completed": "s3"}[category]
	r.tdb.OwnerExec(t, fmt.Sprintf(`SELECT set_config('app.workspace_id', '%s', false);
INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, cycle_id, estimate_points)
VALUES ('%s', '%s', '%s', %d, '%s', 'Issue %s', '%s', '%s', 'k%d', %s, %v)`,
		r.ws, id(fmt.Sprint(tag, issueSeq)), r.ws, r.team, issueSeq, id(r.tag+"it"), tag, id(r.tag+st), category, issueSeq, c, est))
}

// allVisible composes the viewer predicate of a member who sees every live unrestricted issue of the workspace.
type allVisible struct{ ws uuid.UUID }

type wsPred struct{ ws uuid.UUID }

func (p wsPred) Write(b *sqlb.Builder) string {
	return "i.workspace_id = " + b.Arg(p.ws) + " AND i.deleted_at IS NULL AND i.security_level_id IS NULL"
}

func (a allVisible) Compose(context.Context, db.Querier, visibility.Request) (visibility.Composed, error) {
	return visibility.Composed{Where: wsPred{a.ws}}, nil
}
