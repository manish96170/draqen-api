package filter

import (
	"context"
	"testing"
	"time"
)

var evNow = time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC)

const (
	evU1 = "00000000-0000-4000-8000-000000000001"
	evU2 = "00000000-0000-4000-8000-000000000002"
	evT1 = "00000000-0000-4000-8000-000000000201"
)

func evCtx() EvalCtx {
	loc, _ := time.LoadLocation("Asia/Kolkata")
	return EvalCtx{Access: Ctx{MemberType: "internal"}, Viewer: Viewer{UserID: evU1, TeamIDs: []string{evT1}}, Rel: RelCtx{Now: evNow, TZ: loc}}
}

func evalTri(t *testing.T, ec EvalCtx, ast AST, row Snapshot) (Tri, error) {
	t.Helper()
	n := Normalize(ast)
	return EvaluateTri(context.Background(), ec, EntityIssue, Normalized{AST: n, Hash: Hash(n)}, row)
}

func mustTri(t *testing.T, ast AST, row Snapshot, want Tri) {
	t.Helper()
	got, err := evalTri(t, evCtx(), ast, row)
	if err != nil || got != want {
		t.Fatalf("%v on %v: got %v, %v want %v", ast, row, got, err, want)
	}
}

type tc struct {
	name string
	ast  AST
	row  Snapshot
	want Tri
}

func cmp(f, op string, v any) AST { return AST{f: map[string]any{op: v}} }
