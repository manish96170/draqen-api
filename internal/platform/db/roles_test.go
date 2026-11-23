package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func rolesOf(rows ...[]any) *fakePool { return &fakePool{roleRows: rows} }

func role(name string, bypass, super, neon bool) []any { return []any{name, bypass, super, neon} }

func TestRoleViolations(t *testing.T) {
	cases := []struct {
		name string
		rows [][]any
		bad  string
	}{
		{"clean", [][]any{role("draqen_app", false, false, false), role("draqen_system", false, false, false)}, ""},
		{"owner may bypass", [][]any{role("draqen_owner", true, true, true), role("draqen_app", false, false, false)}, ""},
		{"system bypass", [][]any{role("draqen_system", true, false, false)}, "draqen_system has BYPASSRLS"},
		{"app bypass", [][]any{role("draqen_app", true, false, false)}, "draqen_app has BYPASSRLS"},
		{"app superuser", [][]any{role("draqen_app", false, true, false)}, "draqen_app is a superuser"},
		{"app in neon_superuser", [][]any{role("draqen_app", false, false, true)}, "neon_superuser"},
		{"other role in neon_superuser is not app", [][]any{role("draqen_app", false, false, false), role("draqen_reporting", false, false, true)}, ""},
		{"no draqen roles at all", nil, "draqen_app does not exist"},
		{"system superuser without bypass flag", [][]any{role("draqen_app", false, false, false), role("draqen_system", false, true, false)}, "draqen_system is a superuser"},
		{"app role missing", [][]any{role("draqen_system", false, false, false)}, "draqen_app does not exist"},
	}
	for _, c := range cases {
		err := AssertRoles(context.Background(), fakeQuerier{f: rolesOf(c.rows...)})
		if c.bad == "" && err != nil || c.bad != "" && (!errors.Is(err, ErrRoleViolation) || !strings.Contains(err.Error(), c.bad)) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestRolesAreCheckedOncePerProcessBeforeTheFirstTx(t *testing.T) {
	app := rolesOf(role("draqen_app", true, false, false))
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	d.roles.done = false
	ctx := actorCtx(uuid.New(), uuid.New())
	for i := 0; i < 2; i++ {
		if err := d.WithTx(ctx, TxOptions{}, noop); !errors.Is(err, ErrRoleViolation) {
			t.Fatalf("a BYPASSRLS runtime role fails the cold start: %v", err)
		}
	}
	if app.begins != 0 {
		t.Fatal("no transaction may start on a violating database")
	}
	ok := rolesOf(role("draqen_app", false, false, false))
	d, _ = newImpl(ModeNeon, ProfileAPI, ok, nil)
	d.roles.done = false
	_ = d.WithTx(ctx, TxOptions{}, noop)
	ok.roleRows = [][]any{role("draqen_app", true, false, false)}
	if err := d.WithTx(ctx, TxOptions{}, noop); err != nil {
		t.Fatalf("a passed check is cached for the process: %v", err)
	}
}

func TestTransientRoleCheckErrorIsNotCached(t *testing.T) {
	app := &fakePool{roleErr: errBoom, roleRows: [][]any{role("draqen_app", false, false, false)}}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	d.roles.done = false
	d.cfg.WakeRetries = 0
	ctx := actorCtx(uuid.New(), uuid.New())
	if err := d.WithTx(ctx, TxOptions{}, noop); !errors.Is(err, errBoom) {
		t.Fatal(err)
	}
	app.roleErr = nil
	if err := d.WithTx(ctx, TxOptions{}, noop); err != nil {
		t.Fatalf("recovers once the database answers: %v", err)
	}
}

func TestMigrateProfileSkipsTheRoleCheckAndTenantGUCs(t *testing.T) {
	app := &fakePool{roleRows: [][]any{role("draqen_app", true, false, false)}}
	d, _ := newImpl(ModePG, ProfileMigrate, app, nil)
	d.roles.done = false
	d.limits = limitsFor(ProfileMigrate, 0)
	var ti TxInfo
	if err := d.WithTx(context.Background(), TxOptions{}, func(c context.Context, _ Tx) error { ti, _ = TxInfoFrom(c); return nil }); err != nil {
		t.Fatal(err)
	}
	if app.committed != 1 || len(app.txs[0].stmts) != 0 || ti.Q == nil {
		t.Fatalf("%v %+v", app.txs[0].stmts, ti)
	}
}
