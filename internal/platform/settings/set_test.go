package settings

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func codeOf(t *testing.T, err error) string {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("want *settings.Error, got %T %v", err, err)
	}
	if len(e.Fields) > 0 {
		return e.Fields[0].Code
	}
	return e.Code
}

// RULE-18 write path: type class, json_schema, instance_max, each a field error on "value".
func TestValidateValue(t *testing.T) {
	e, _ := newEngine(t, mustReg(t, ex), nil)
	cases := []struct {
		key, val, want string
	}{
		{"comments.allow_threads", `true`, ""},
		{"comments.allow_threads", `"true"`, "wrong_type"},
		{"comments.allow_threads", `nope`, "invalid_json"},
		{"comments.allow_edit_window_minutes", `30`, ""},
		{"comments.allow_edit_window_minutes", `1.5`, "wrong_type"},
		{"comments.allow_edit_window_minutes", `-1`, "schema"},
		{"comments.allow_edit_window_minutes", `525601`, "schema"},
		{"workflow.transition_mode", `"strict"`, ""},
		{"workflow.transition_mode", `"loose"`, "schema"},
		{"workflow.transition_mode", `1`, "wrong_type"},
		{"customers.hide_label_id", `null`, ""},
		{"customers.hide_label_id", `"7b7f2a52-9d0c-4d4c-8f35-0f6f0c1d2a11"`, ""},
		{"customers.hide_label_id", `"not-a-uuid"`, "wrong_type"},
		{"files.max_upload_bytes", `5242880`, ""},
		{"test.capped", `9437185`, "instance_max"},
		{"test.capped", `9437184`, ""},
		{"files.max_upload_bytes", `99999999`, "schema"},
		{"test.layout", `{"v":1}`, ""},
	}
	for _, c := range cases {
		def, _ := e.reg.Def(Key(c.key))
		err := e.validateValue(def, j(c.val))
		if c.want == "" && err != nil || c.want != "" && (err == nil || codeOf(t, err) != c.want) {
			t.Errorf("%s = %s: got %v, want %q", c.key, c.val, err, c.want)
		}
	}
}

// Deferred scopes refuse loudly with SQLSTATE 0A000 and never reach the database (item 62); a nil tx would panic on any statement.
func TestSetRefusesDeferredScopes(t *testing.T) {
	e, _ := newEngine(t, mustReg(t, ex), nil)
	ctx := ctxFor(wsA, nil, true)
	var tx db.Tx = noSQLTx{}
	cases := []struct {
		key string
		sc  string
	}{{"test.layout", ScopeRole}, {"test.layout", ScopeUser}, {"comments.allow_threads", ScopeTeam}, {"service_desk.sender_name_mode", ScopeProject}}
	for _, c := range cases {
		s := Source{c.sc, team}
		for name, err := range map[string]error{
			"Set":   e.Set(ctx, tx, wsA, Key(c.key), s, j(`{"v":1}`), usr),
			"Reset": e.Reset(ctx, tx, wsA, Key(c.key), s, usr),
			"Lock":  e.Lock(ctx, tx, wsA, Key(c.key), s, true, usr),
		} {
			var pg *pgconn.PgError
			if !errors.Is(err, ErrScopeDeferred) || !errors.As(err, &pg) || pg.Code != "0A000" || codeOf(t, err) != "scope_unavailable" {
				t.Errorf("%s %s %s: want ErrScopeDeferred with SQLSTATE 0A000, got %v", name, c.key, c.sc, err)
			}
		}
	}
	// a scope the key does not allow is a different, earlier refusal
	if err := e.Set(ctx, noSQLTx{}, wsA, "test.layout", Source{ScopeTeam, team}, j(`{}`), usr); codeOf(t, err) != "scope_not_allowed" {
		t.Errorf("team on test.layout: %v", err)
	}
}

func TestSetRefusesBadTargetsAndKeys(t *testing.T) {
	e, _ := newEngine(t, mustReg(t, ex), nil)
	ctx := ctxFor(wsA, nil, true)
	set := func(ws uuid.UUID, key string, s Source) error {
		return e.Set(ctx, noSQLTx{}, ws, Key(key), s, j(`true`), usr)
	}
	if err := set(wsA, "comments.allow_threads", Source{ScopeWorkspace, wsB}); codeOf(t, err) != "scope_target" {
		t.Errorf("workspace scope of another workspace: %v", err)
	}
	if err := set(wsA, "comments.allow_threads", Source{ScopeWorkspace, uuid.Nil}); codeOf(t, err) != "scope_target" {
		t.Errorf("nil target: %v", err)
	}
	if err := set(wsA, "comments.allow_threads", Source{"planet", wsA}); codeOf(t, err) != "scope_not_allowed" {
		t.Errorf("unknown scope: %v", err)
	}
	if err := set(wsB, "comments.allow_threads", Source{ScopeWorkspace, wsB}); !errors.Is(err, ErrForeignWorkspace) {
		t.Errorf("another workspace than the transaction: %v", err)
	}
	if err := set(wsA, "no.such_key", Source{ScopeWorkspace, wsA}); !errors.Is(err, ErrUnknownKey) {
		t.Errorf("unknown key: %v", err)
	}
	if err := e.Set(context.Background(), noSQLTx{}, wsA, "comments.allow_threads", Source{ScopeWorkspace, wsA}, j(`true`), usr); !errors.Is(err, ErrNoTxContext) {
		t.Errorf("no transaction: %v", err)
	}
	if err := e.Set(ctx, noSQLTx{}, wsA, "comments.allow_threads", Source{ScopeWorkspace, wsA}, j(`"x"`), usr); codeOf(t, err) != "wrong_type" {
		t.Errorf("bad value is refused before any SQL: %v", err)
	}
}

func TestDeleteScopeRefusesWorkspaceAndNil(t *testing.T) {
	e, _ := newEngine(t, mustReg(t, ex), nil)
	ctx := ctxFor(wsA, nil, true)
	for _, c := range []struct {
		sc string
		id uuid.UUID
	}{{ScopeWorkspace, wsA}, {ScopeTeam, uuid.Nil}, {"planet", team}} {
		if err := e.DeleteScope(ctx, noSQLTx{}, wsA, c.sc, c.id); codeOf(t, err) != "scope_target" {
			t.Errorf("%v: %v", c, err)
		}
	}
}

// The trigger's refusal of a deferred scope (U96, SQLSTATE 0A000) comes back as the same typed error as the Go gate.
func TestMapWriteTurnsTheTriggerRefusalIntoTheDeferredError(t *testing.T) {
	err := mapWrite(&pgconn.PgError{Code: "0A000"}, ScopeTeam)
	var pg *pgconn.PgError
	if !errors.Is(err, ErrScopeDeferred) || !errors.As(err, &pg) || pg.Code != "0A000" || codeOf(t, err) != "scope_unavailable" {
		t.Fatalf("0A000 must become ErrScopeDeferred: %v", err)
	}
	other := &pgconn.PgError{Code: "23514"}
	if got := mapWrite(other, ScopeTeam); got != error(other) {
		t.Fatalf("other errors pass through unchanged: %v", got)
	}
}
