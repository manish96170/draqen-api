package settings

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestCheckType(t *testing.T) {
	r := mustReg(t, ex)
	ok := map[string]error{
		"bool":    CheckType[bool](r, "comments.allow_threads"),
		"int":     CheckType[int64](r, "comments.allow_edit_window_minutes"),
		"int32":   CheckType[int32](r, "issues.max_sub_issue_depth"),
		"enum":    CheckType[string](r, "workflow.transition_mode"),
		"uuid":    CheckType[uuid.UUID](r, "customers.hide_label_id"),
		"uuidptr": CheckType[*uuid.UUID](r, "customers.hide_label_id"),
		"json":    CheckType[map[string]any](r, "test.layout"),
	}
	for k, err := range ok {
		if err != nil {
			t.Errorf("%s: %v", k, err)
		}
	}
	for name, err := range map[string]error{
		"string for a bool":  CheckType[string](r, "comments.allow_threads"),
		"bool for an int":    CheckType[bool](r, "comments.allow_edit_window_minutes"),
		"float for an int":   CheckType[float64](r, "comments.allow_edit_window_minutes"),
		"int for an enum":    CheckType[int](r, "workflow.transition_mode"),
		"bool for a uuidref": CheckType[bool](r, "customers.hide_label_id"),
	} {
		if !errors.Is(err, ErrTypeMismatch) {
			t.Errorf("%s: want ErrTypeMismatch, got %v", name, err)
		}
	}
	if err := CheckType[bool](r, "no.such_key"); !errors.Is(err, ErrUnknownKey) {
		t.Errorf("unknown key: %v", err)
	}
}

func TestGetAndAliases(t *testing.T) {
	q := &fakeQ{rows: map[uuid.UUID][]fakeRow{wsA: {
		fr(ScopeWorkspace, wsA, "comments.allow_edit_window_minutes", `45`, false),
		fr(ScopeTeam, team, "comments.allow_edit_window_minutes", `5`, false),
		fr(ScopeWorkspace, wsA, "customers.hide_label_id", `"7b7f2a52-9d0c-4d4c-8f35-0f6f0c1d2a11"`, false),
	}}}
	e, _ := newEngine(t, mustReg(t, ex), nil)
	ctx := ctxFor(wsA, q, false)
	n, err := Get[int](ctx, e, q, wsA, "comments.allow_edit_window_minutes", Context{})
	if err != nil || n != 45 {
		t.Fatalf("Get = %d, %v", n, err)
	}
	if n, _ = GetAt[int](ctx, e, q, wsA, Source{ScopeTeam, team}, "comments.allow_edit_window_minutes"); n != 5 {
		t.Fatalf("GetAt team = %d", n)
	}
	if n, _ = GetAt[int](ctx, e, q, wsA, Source{ScopeWorkspace, wsA}, "comments.allow_edit_window_minutes"); n != 45 {
		t.Fatalf("GetAt workspace = %d", n)
	}
	if _, err = Get[bool](ctx, e, q, wsA, "comments.allow_edit_window_minutes", Context{}); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("mismatch must be an error, not false: %v", err)
	}
	if _, err = GetAt[int](ctx, e, q, wsA, Source{ScopeProject, team}, "comments.allow_edit_window_minutes"); !errors.Is(err, ErrScopeDeferred) {
		t.Fatalf("project has no resolution: %v", err)
	}
	id, _ := Get[*uuid.UUID](ctx, e, q, wsA, "customers.hide_label_id", Context{})
	if id == nil || id.String() != "7b7f2a52-9d0c-4d4c-8f35-0f6f0c1d2a11" {
		t.Fatalf("uuid_ref = %v", id)
	}
	v, src, err := Effective(ctx, e, q, wsA, "comments.allow_edit_window_minutes", team)
	if err != nil || v != float64(5) || src != "team:"+team.String() {
		t.Fatalf("Effective = %v %q %v", v, src, err)
	}
	if v, src, _ = Effective(ctx, e, q, wsA, "comments.allow_threads", uuid.Nil); v != true || src != "default" {
		t.Fatalf("Effective default = %v %q", v, src)
	}
	if _, _, err = Effective(ctx, e, q, wsB, "comments.allow_threads", uuid.Nil); !errors.Is(err, ErrForeignWorkspace) {
		t.Fatalf("Effective must return the error: %v", err)
	}
}

func TestListScopeResolvesEveryKeyOfTheScope(t *testing.T) {
	q := &fakeQ{rows: map[uuid.UUID][]fakeRow{wsA: {fr(ScopeWorkspace, wsA, "comments.allow_threads", `false`, false)}}}
	e, _ := newEngine(t, mustReg(t, ex), nil)
	ctx := ctxFor(wsA, q, false)
	got, err := e.ListScope(ctx, q, wsA, Source{ScopeTeam, team})
	must(t, err)
	want := 0
	for _, d := range e.reg.All() {
		if in(ScopeTeam, d.Scopes) {
			want++
		}
	}
	if len(got) != want || q.count() != 1 {
		t.Fatalf("keys = %d (want %d), queries = %d", len(got), want, q.count())
	}
	for _, r := range got {
		if r.Key == "comments.allow_threads" && string(r.Value) != "false" {
			t.Fatalf("a team sees the workspace value: %+v", r)
		}
	}
	if _, err = e.ListScope(ctx, q, wsA, Source{ScopeProject, team}); !errors.Is(err, ErrScopeDeferred) {
		t.Fatalf("project: %v", err)
	}
}

func TestSyncRefusesEmptyRegistry(t *testing.T) {
	empty, err := newRegistry(nil, nil)
	must(t, err)
	if _, err := SyncAs(context.Background(), noSQLTx{}, empty, t0); !errors.Is(err, errEmptyRegistry) {
		t.Fatalf("an empty registry would deprecate every key: %v", err)
	}
}
