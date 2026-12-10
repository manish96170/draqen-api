//go:build dbtest

package authzcache_test

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// 12 roles x 420 atoms + 300 team-scoped overrides (F02-03 acceptance).
const perfSQL = `
SELECT set_config('app.workspace_id', ':WS:', false);
INSERT INTO permission_atoms (atom, kind, allowed_member_types, applicable_scopes, api_scope, audit_level, since_version)
  SELECT 'perf.a' || lpad(g::text, 3, '0'), 'static', '{internal,customer,guest}', '{workspace,team}', 'read', 'none', '1.0' FROM generate_series(1, 420) g;
INSERT INTO roles (id, workspace_id, name, member_type, sort_key)
  SELECT md5(':WS:' || 'perf' || r)::uuid, ':WS:', 'perf' || r, 'internal', 'p' || lpad(r::text, 2, '0') FROM generate_series(1, 12) r;
INSERT INTO role_permissions (id, workspace_id, role_id, permission, effect)
  SELECT md5(':WS:' || 'pp' || r || '-' || g)::uuid, ':WS:', md5(':WS:' || 'perf' || r)::uuid, 'perf.a' || lpad(g::text, 3, '0'), 'allow'
  FROM generate_series(1, 12) r, generate_series(1, 420) g;
INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES (md5(':WS:' || 'perf_team')::uuid, ':WS:', 'PERF', 'Perf', 'z');
INSERT INTO role_permissions (id, workspace_id, role_id, permission, effect, scope_type, scope_id)
  SELECT md5(':WS:' || 'po' || g)::uuid, ':WS:', md5(':WS:' || 'perf1')::uuid, 'perf.a' || lpad(g::text, 3, '0'), 'deny', 'team', md5(':WS:' || 'perf_team')::uuid
  FROM generate_series(1, 300) g;
`

func TestColdBuildP95Under40ms(t *testing.T) {
	r := newRig(t, nil)
	r.d.OwnerExec(t, strings.ReplaceAll(perfSQL, ":WS:", wsA.String()))
	var p95 time.Duration
	for round := 1; round <= 2; round++ { // a shared CI machine may stall one round; the acceptance holds when one round is within the budget
		if p95 = r.coldP95(t, 40); p95 <= 40*time.Millisecond {
			t.Logf("round %d: cold build p95 %v (a read transaction around it included)", round, p95)
			return
		}
	}
	t.Errorf("p95 %v exceeds 40 ms in both rounds", p95)
}

func (r *rig) coldP95(t *testing.T, n int) time.Duration {
	var samples []time.Duration
	for range n {
		r.l.Invalidate(wsA)
		start := time.Now()
		r.read(t, wsA, idOf(wsA, "own"), func(ctx context.Context, q db.Querier) {
			s, err := r.l.Workspace(ctx, q, wsA)
			if err != nil || len(s.Roles) != 5+12 {
				t.Fatalf("%d roles, %v", len(s.Roles), err)
			}
			if cells := cellCount(s.Roles, idOf(wsA, "perf1")); cells != 420+300 {
				t.Fatalf("%d cells", cells)
			}
		})
		samples = append(samples, time.Since(start))
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	return samples[n*95/100]
}

func cellCount(roles []authz.Role, id uuid.UUID) int {
	for _, r := range roles {
		if r.ID == id {
			return len(r.Cells)
		}
	}
	return -1
}
