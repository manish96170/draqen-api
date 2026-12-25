package filter

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

var (
	testWS     = uuid.MustParse("00000000-0000-4000-8000-0000000000aa")
	testTeam   = uuid.MustParse("00000000-0000-4000-8000-000000000201")
	testViewer = "00000000-0000-4000-8000-000000000001"
)

// fragFn is a fragment written by the test.
type fragFn func(b *sqlb.Builder) string

func (f fragFn) Write(b *sqlb.Builder) string { return f(b) }

// tenantFrag and layer build what platform/visibility emits: sqlb.And of the tenant term and the layers.
func tenantFrag(ws string) sqlb.Fragment {
	return fragFn(func(b *sqlb.Builder) string {
		return "i.workspace_id = " + b.Arg(ws) + "::uuid AND i.deleted_at IS NULL"
	})
}

func layer(f func(b *sqlb.Builder) string) sqlb.Fragment { return fragFn(f) }

func mustVis(t testing.TB, f sqlb.Fragment) Visibility {
	t.Helper()
	v, err := FromComposed(visibility.Composed{Where: f})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func visTeams(ids ...string) Visibility {
	v, err := FromComposed(visibility.Composed{Where: sqlb.And(tenantFrag(testWS.String()), layer(func(b *sqlb.Builder) string { return "i.team_id = ANY(" + b.Arg(ids) + "::uuid[])" }))})
	if err != nil {
		panic(err)
	}
	return v
}

func testCC() CompileCtx {
	loc, _ := time.LoadLocation("Asia/Kolkata")
	return CompileCtx{WorkspaceID: testWS, Access: Ctx{MemberType: "internal"}, Viewer: Viewer{UserID: testViewer, TeamIDs: []string{testTeam.String()}},
		Rel: RelCtx{Now: time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC), TZ: loc}}
}

func compileAST(t testing.TB, ast AST, vis Visibility) (Compiled, error) {
	t.Helper()
	n := Normalize(ast)
	return Compile(context.Background(), testCC(), EntityIssue, Normalized{AST: n, Hash: Hash(n)}, vis)
}

func TestCompileMarkerAndOrder(t *testing.T) {
	c, err := compileAST(t, AST{"priority": map[string]any{"eq": 1.0}}, visTeams("t1"))
	if err != nil {
		t.Fatal(err)
	}
	w := c.Where
	head := strings.Index(w, "i.workspace_id = $1::uuid AND i.deleted_at IS NULL AND i.archived_at IS NULL")
	mark, vis, user := strings.Index(w, visMarker), strings.Index(w, "i.team_id = ANY($3::uuid[])"), strings.Index(w, "i.priority")
	if head != 0 || mark <= head || vis <= mark || user <= vis || strings.Count(w, visMarker) != 1 {
		t.Fatalf("order: %s", w)
	}
	if len(c.Args) != 4 || c.Args[0] != testWS.String() {
		t.Fatalf("args %v", c.Args)
	}
}

func TestCompileIncludeArchivedIsAFlagNotAST(t *testing.T) {
	cc := testCC()
	cc.IncludeArchived = true
	n := Normalize(AST{"archived_at": map[string]any{"null": true}})
	c, err := Compile(context.Background(), cc, EntityIssue, Normalized{AST: n}, visTeams("t1"))
	if err != nil || strings.Contains(strings.SplitN(c.Where, visMarker, 2)[0], "archived_at IS NULL") {
		t.Fatalf("%v %s", err, c.Where)
	}
	c, _ = compileAST(t, AST{"archived_at": map[string]any{"null": false}}, visTeams("t1"))
	if !strings.Contains(strings.SplitN(c.Where, visMarker, 2)[0], "i.archived_at IS NULL") {
		t.Fatalf("default must exclude archived: %s", c.Where)
	}
}

var wsBeforeSub = regexp.MustCompile(`FROM (issue_\w+|users|labels|statuses) \w+ WHERE \w+\.workspace_id = \$\d+::uuid`)

func TestEverySubqueryCarriesConstantWorkspace(t *testing.T) {
	for _, f := range []AST{
		{"has_sla": map[string]any{"eq": true}, "sla_state": map[string]any{"in": []any{"ok", "met"}}},
		{"assignee": map[string]any{"eq": "me"}, "labels": map[string]any{"nin": []any{testTeam.String()}}},
		{"assignee": map[string]any{"null": true}},
	} {
		c, err := compileAST(t, f, visTeams("t1"))
		if err != nil {
			t.Fatal(err)
		}
		if n, m := strings.Count(c.Where, " FROM "), len(wsBeforeSub.FindAllString(c.Where, -1)); n != m || n == 0 {
			t.Errorf("%d subqueries, %d with a workspace bind: %s", n, m, c.Where)
		}
	}
}

func TestNotCompilableIsExplicit(t *testing.T) {
	for _, f := range []AST{
		{"labels": map[string]any{"some": map[string]any{"name": map[string]any{"eq": "bug"}}}},
		{"state": map[string]any{"type": map[string]any{"eq": "started"}}},
		{"description": map[string]any{"contains": "x"}},
		{"identifier": map[string]any{"eq": "AB-1"}},
	} {
		if _, err := compileAST(t, f, visTeams("t1")); !errors.Is(err, ErrNotCompilable) {
			t.Errorf("%v: %v", f, err)
		}
	}
	if _, err := Compile(context.Background(), testCC(), EntityProject, Normalized{AST: AST{}}, visTeams("t")); !errors.Is(err, ErrNotCompilable) {
		t.Error("project must not compile yet")
	}
}

func TestInvalidFilterIsRefused(t *testing.T) {
	_, err := compileAST(t, AST{"no_such_field": map[string]any{"eq": 1.0}}, visTeams("t1"))
	var inv *InvalidFilterError
	if !errors.As(err, &inv) || inv.Problems[0].Code != CodeUnknownField {
		t.Fatalf("%v", err)
	}
}

func TestLimitsBoundTheStatement(t *testing.T) {
	big := make([]any, MaxInValues)
	for i := range big {
		big[i] = float64(i % 5)
	}
	var and []any
	for i := 0; i < 8; i++ {
		and = append(and, AST{"priority": map[string]any{"in": big, "nin": big}})
	}
	c, err := compileAST(t, AST{"and": and}, visTeams("t1"))
	if err != nil || len(c.Args) > MaxCompiledArgs {
		t.Fatalf("%v args %d", err, len(c.Args))
	}
}
