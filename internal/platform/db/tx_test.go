package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func noop(context.Context, Tx) error { return nil }

func TestSetContextIsFirstStatementWithFourArgsAndEpochs(t *testing.T) {
	app := &fakePool{roles: 3, subject: 7}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	ws, user := uuid.New(), uuid.New()
	var got TxInfo
	err := d.WithTx(actorCtx(ws, user), TxOptions{}, func(c context.Context, tx Tx) error {
		got, _ = TxInfoFrom(c)
		_, _ = tx.Exec(c, "UPDATE t SET a = 1")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	st := app.txs[0].stmts[0]
	if st.sql != setContextSQL || st.args[0] != ws || st.args[1] != user || st.args[2] != "internal" || st.args[3] != "user" {
		t.Fatalf("%+v", st)
	}
	if st.args[4] != "10000" || st.args[5] != "3000" || st.args[6] != "15000" {
		t.Fatalf("per-tx timeouts: %v", st.args[4:])
	}
	if got.Epochs != (reqctx.Epochs{Roles: 3, Subject: 7}) || got.Workspace != ws || got.User != user || got.Q == nil {
		t.Fatalf("%+v", got)
	}
	if strings.Join(app.log, ",") != "begin,q:SELECT,x:UPDATE,commit" {
		t.Fatalf("no statement may sit between fn and commit (DEC-2): %v", app.log)
	}
}

func TestNilIDsAreSentAsNull(t *testing.T) {
	app := &fakePool{}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	a := reqctx.Actor{UserID: uuid.New(), MemberType: "guest", ActorType: "api_key"}
	if err := d.WithTx(reqctx.WithActor(context.Background(), a), TxOptions{}, noop); err != nil {
		t.Fatal(err)
	}
	if args := app.txs[0].stmts[0].args; args[0] != nil || args[1] == nil {
		t.Fatalf("pre-tenant actor: ws NULL, user set: %v", args)
	}
}

func TestFailClosedContextRules(t *testing.T) {
	app := &fakePool{}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	bad := func(m reqctx.MemberType, a reqctx.ActorType) context.Context {
		return reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: uuid.New(), MemberType: m, ActorType: a})
	}
	cases := map[string]struct {
		ctx  context.Context
		want error
	}{
		"no actor":          {context.Background(), ErrNoActor},
		"empty actor":       {reqctx.WithActor(context.Background(), reqctx.Actor{MemberType: "internal", ActorType: "user"}), ErrNoActor},
		"unknown member":    {bad("owner", "user"), ErrBadActor},
		"unknown actor":     {bad("internal", "root"), ErrBadActor},
		"missing member":    {bad("", "user"), ErrBadActor},
		"capitalised actor": {bad("internal", "User"), ErrBadActor},
	}
	for name, c := range cases {
		if err := d.WithTx(c.ctx, TxOptions{}, noop); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if app.begins != 0 {
		t.Fatal("nothing may reach the database when the context is refused")
	}
}

func TestVocabularies(t *testing.T) {
	for _, a := range []string{"user", "api_key", "app", "rule", "loop", "integration", "sync", "import", "system", "share_link"} {
		if !actorTypes[a] {
			t.Errorf("actor type %s missing", a)
		}
	}
	if len(actorTypes) != 10 || len(memberTypes) != 3 {
		t.Fatal("closed lists must match data-model/01 3.0.1")
	}
}

func TestWorkspaceOverrideUsesSystemActor(t *testing.T) {
	app := &fakePool{}
	d, _ := newImpl(ModeNeon, ProfileWorker, app, &fakePool{})
	ws := uuid.New()
	if err := d.WithTx(actorCtx(uuid.New(), uuid.New()), TxOptions{Workspace: ws}, noop); err != nil {
		t.Fatal(err)
	}
	args := app.txs[0].stmts[0].args
	if args[0] != ws || args[1] != nil || args[3] != "system" || args[2] != "internal" {
		t.Fatalf("%v", args)
	}
	if err := d.WithTx(context.Background(), TxOptions{Workspace: ws}, noop); err != nil {
		t.Fatalf("Workspace alone is enough: %v", err)
	}
}

func TestSystemTxRunsOnSystemPoolWithoutTenantGUCs(t *testing.T) {
	app, sys := &fakePool{}, &fakePool{}
	d, _ := newImpl(ModeNeon, ProfileWorker, app, sys)
	var ti TxInfo
	err := d.WithTx(context.Background(), TxOptions{System: true}, func(c context.Context, _ Tx) error { ti, _ = TxInfoFrom(c); return nil })
	if err != nil || app.begins != 0 || sys.begins != 1 {
		t.Fatalf("%v app=%d sys=%d", err, app.begins, sys.begins)
	}
	if sys.txs[0].stmts[0].sql != timeoutsSQL || ti.Epochs != (reqctx.Epochs{}) || ti.User != uuid.Nil {
		t.Fatalf("%+v %+v", sys.txs[0].stmts, ti)
	}
}
