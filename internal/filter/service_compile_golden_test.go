package filter

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/golden/*.sql")

var ws = regexp.MustCompile(`\s+`)

func norm1(s string) string { return strings.TrimSpace(ws.ReplaceAllString(s, " ")) }

// composerFor builds what platform/visibility emits (tenant term plus layers through sqlb.And) per S8 note 0 and 01 4.4: the effective
// team set (pinned team as `= $T`, the set as ANY, or no team layer when the set is every team) and the two-branch customer UNION.
func composerFor(t *testing.T, kind string, teams []string, pin uuid.UUID) Visibility {
	t.Helper()
	body := func(b *sqlb.Builder) string {
		switch kind {
		case "all":
			return "i.security_level_id IS NULL"
		case "teams":
			if pin != uuid.Nil {
				for _, tm := range teams {
					if tm == pin.String() {
						return "i.team_id = " + b.Arg(pin.String()) + "::uuid AND i.security_level_id IS NULL"
					}
				}
				return "i.id IS NULL"
			}
			return "i.team_id = ANY(" + b.Arg(teams) + "::uuid[]) AND i.security_level_id IS NULL"
		}
		return "i.id IN (SELECT x.id FROM issues x WHERE x.workspace_id = " + b.Arg(testWS.String()) + "::uuid AND x.deleted_at IS NULL AND x.archived_at IS NULL" +
			" AND x.visibility = 'customer_shared' AND x.customer_id = " + b.Arg(testTeam.String()) + "::uuid UNION SELECT x.id FROM issue_shares s" +
			" JOIN issues x ON x.workspace_id = s.workspace_id AND x.id = s.issue_id WHERE s.workspace_id = " + b.Arg(testWS.String()) +
			"::uuid AND s.user_id = " + b.Arg(testViewer) + "::uuid AND s.revoked_at IS NULL)"
	}
	if kind == "teams" && pin != uuid.Nil && !slices.Contains(teams, pin.String()) {
		v, err := FromComposed(visibility.Composed{DenyAll: true, Where: layer(func(*sqlb.Builder) string { return "FALSE" })})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	return mustVis(t, sqlb.And(tenantFrag(testWS.String()), layer(body)))
}

func goldenCases() map[string]func(t *testing.T) (Compiled, error) {
	team2 := "00000000-0000-4000-8000-000000000202"
	ast := func(f AST, kind string, teams ...string) func(t *testing.T) (Compiled, error) {
		return func(t *testing.T) (Compiled, error) {
			cc := testCC()
			n := Normalize(f)
			pl, err := Plan(t.Context(), cc, EntityIssue, Normalized{AST: n})
			if err != nil {
				return Compiled{}, err
			}
			return compileWith(t, cc, n, composerFor(t, kind, teams, pl.PinTeam))
		}
	}
	pin := AST{"team": map[string]any{"eq": testTeam.String()}, "priority": map[string]any{"lte": 2.0}}
	return map[string]func(t *testing.T) (Compiled, error){
		"s8a_pinned_team_in_set":  ast(pin, "teams", testTeam.String(), team2),
		"s8a_pinned_team_not_in":  ast(pin, "teams", team2),
		"s8a_all_teams_no_clause": ast(AST{"priority": map[string]any{"eq": 1.0}}, "all"),
		"s8d_unpinned_any":        ast(AST{"priority": map[string]any{"eq": 1.0}}, "teams", testTeam.String(), team2),
		"s8b_workspace_in_subqueries": ast(AST{"assignee": map[string]any{"in": []any{testViewer}}, "labels": map[string]any{"null": true},
			"has_sla": map[string]any{"eq": true}}, "teams", testTeam.String()),
		"s8c_customer_union": ast(AST{"title": map[string]any{"startsWith": "50%_"}}, "customer"),
		"or_top_level":       ast(AST{"or": []any{AST{"priority": map[string]any{"eq": 1.0}}, AST{"estimate": map[string]any{"null": true}}}}, "all"),
	}
}

func compileWith(t *testing.T, cc CompileCtx, n AST, vis Visibility) (Compiled, error) {
	t.Helper()
	return Compile(t.Context(), cc, EntityIssue, Normalized{AST: n, Hash: Hash(n)}, vis)
}

func TestCompileGolden(t *testing.T) {
	for name, fn := range goldenCases() {
		t.Run(name, func(t *testing.T) {
			c, err := fn(t)
			if err != nil {
				t.Fatal(err)
			}
			got := fmt.Sprintf("%s\n-- args: %v\n-- plan: %+v\n", norm1(c.Where), c.Args, c.Plan)
			path := filepath.Join("testdata", "golden", name+".sql")
			if *updateGolden {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil || string(want) != got {
				t.Fatalf("golden %s differs (run with -update)\n got: %s\nwant: %s", name, got, want)
			}
		})
	}
}

func TestGoldenShapes(t *testing.T) {
	cs := goldenCases()
	one := func(n string) string { c, _ := cs[n](t); return norm1(c.Where) }
	if w := one("s8a_pinned_team_in_set"); !strings.Contains(w, "i.team_id = $3::uuid AND") || strings.Contains(w, "ANY") {
		t.Errorf("pinned team must be `= $T`, never ANY on top: %s", w)
	}
	if w := one("s8a_pinned_team_not_in"); !strings.Contains(w, "(FALSE)") {
		t.Errorf("a pinned team outside the set is FALSE: %s", w)
	}
	if w := one("s8a_all_teams_no_clause"); strings.Contains(w, "team_id") {
		t.Errorf("no team clause when the set is every team: %s", w)
	}
	if w := one("s8c_customer_union"); strings.Count(w, " UNION ") != 1 || strings.Count(w, visMarker) != 1 {
		t.Errorf("customer union: %s", w)
	}
}
