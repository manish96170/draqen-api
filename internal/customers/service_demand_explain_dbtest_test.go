//go:build dbtest

package customers_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// planOf explains a statement AS THE APP ROLE in a tenant transaction, with sequential scans disabled so the plan names an index whenever one can serve it.
func (q *reqRig) planOf(t *testing.T, sql string, args ...any) string {
	t.Helper()
	var plan strings.Builder
	err := q.h.WithTx(bg, db.TxOptions{Workspace: q.ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "EXPLAIN "+sql, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var l string
			if err = rows.Scan(&l); err != nil {
				return err
			}
			plan.WriteString(l + "\n")
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return plan.String()
}

// topStmt is the shape of repo_top.go: cond, the team pin on both tables when set, order.
const topStmt = `SELECT i.id FROM issue_support s JOIN issues i ON (i.workspace_id, i.id) = (s.workspace_id, s.issue_id)
WHERE s.workspace_id = $1 AND %s%s ORDER BY %s LIMIT 10`

// Index 16 (data-model 02): team-pinned customer ordering and workspace revenue ordering are served by ix_issue_support_demand and _rev. The REQUESTS ordering
// (demand_request_count) has NO index: it filters on demand_request_count > 0 through the revenue index and sorts (reported gap). A WORKSPACE-wide customers
// ordering without a team pin also has no usable index (the key starts with team_id).
func TestTopRequestedExplainAsTheAppRole(t *testing.T) {
	q := newReqRig(t, "ex1", nil)
	q.seedRanking(t)
	q.owner(t, `INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key)
SELECT md5(':WS:x' || g)::uuid, ':WS:', md5(':WS:t')::uuid, 1000 + g, md5(':WS:it')::uuid, 'x', md5(':WS:st-started')::uuid, 'started', 'x' || g FROM generate_series(1, 20000) g;
INSERT INTO issue_support (workspace_id, issue_id, team_id, demand_customer_count, demand_request_count, demand_revenue_cents)
SELECT ':WS:', md5(':WS:x' || g)::uuid, md5(':WS:t')::uuid, CASE WHEN g % 50 = 0 THEN 1 + g % 7 ELSE 0 END, CASE WHEN g % 50 = 0 THEN 1 + g % 9 ELSE 0 END, CASE WHEN g % 50 = 0 THEN g * 10 ELSE 0 END FROM generate_series(1, 20000) g;
ANALYZE issues; ANALYZE issue_support`)
	teamID := q.ownerStr(t, `SELECT md5(':WS:t')::uuid::text`)
	cust := q.planOf(t, fmt.Sprintf(topStmt, "s.demand_customer_count > 0", " AND s.team_id = $2 AND i.team_id = $2", "s.demand_customer_count DESC, s.issue_id DESC"), q.ws, teamID)
	if !strings.Contains(cust, "ix_issue_support_demand ") && !strings.Contains(cust, "ix_issue_support_demand\n") {
		t.Errorf("team-pinned customers ordering does not use ix_issue_support_demand:\n%s", cust)
	}
	rev := q.planOf(t, fmt.Sprintf(topStmt, "s.demand_request_count > 0", "", "s.demand_revenue_cents DESC, s.issue_id DESC"), q.ws)
	if !strings.Contains(rev, "ix_issue_support_demand_rev") {
		t.Errorf("workspace revenue ordering does not use ix_issue_support_demand_rev:\n%s", rev)
	}
	reqs := q.planOf(t, fmt.Sprintf(topStmt, "s.demand_request_count > 0", "", "s.demand_request_count DESC, s.issue_id DESC"), q.ws)
	if !strings.Contains(reqs, "Sort") {
		t.Errorf("the requests ordering is expected to sort (no index serves it):\n%s", reqs)
	}
}
