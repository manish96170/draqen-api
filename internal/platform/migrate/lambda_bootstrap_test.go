package migrate

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func testBackend(t *testing.T, st store, mutate func(*LambdaDeps)) Backend {
	t.Helper()
	d := LambdaDeps{
		DSN:      func(context.Context) (string, error) { return "postgres://m@h/db", nil },
		Dir:      writeTree(t),
		Release:  "1.0.0",
		LockWait: 200 * time.Millisecond,
		open:     func(context.Context, string) (store, func(), error) { return st, func() {}, nil },
	}
	if mutate != nil {
		mutate(&d)
	}
	return NewLambdaBackend(d)
}

func TestBackendUpStatusAndBootstrap(t *testing.T) {
	st := newFake()
	b := testBackend(t, st, nil)
	if recs, err := b.Up(context.Background(), "", false); err != nil || len(recs) != 4 {
		t.Fatalf("%v %v", recs, err)
	}
	rows, err := b.Status(context.Background())
	if err != nil || len(rows) != 4 || rows[0].State != "applied" {
		t.Fatalf("%v %v", rows, err)
	}
	if err := b.Bootstrap(context.Background()); err != nil || len(st.lk) != 0 {
		t.Fatalf("%v lock held=%d", err, len(st.lk))
	}
	rep, err := b.CheckContract(context.Background(), "")
	if err != nil || !rep.Allowed {
		t.Fatalf("%+v %v", rep, err)
	}
}

func TestBackendReleaseRules(t *testing.T) {
	st := newFake()
	noRel := testBackend(t, st, func(d *LambdaDeps) { d.Release = "" })
	for _, rel := range []string{"", "latest"} {
		if _, err := noRel.Up(context.Background(), rel, false); err == nil || len(st.applied) != 0 {
			t.Errorf("release %q: %v", rel, err)
		}
	}
	if _, err := noRel.Up(context.Background(), "2.0.0", false); err != nil || st.applied[0].Release != "2.0.0" {
		t.Fatalf("the event release is used: %v", err)
	}
	if _, err := noRel.Status(context.Background()); err != nil {
		t.Fatalf("status needs no release: %v", err)
	}
}

func TestBackendFailuresAreFixedTextWithoutInternals(t *testing.T) {
	secret := "password=hunter2 host=db.internal"
	cases := map[string]struct {
		mutate func(*LambdaDeps)
		code   string
	}{
		"no dsn reader":  {func(d *LambdaDeps) { d.DSN = nil }, CodeConfig},
		"dsn read fails": {func(d *LambdaDeps) { d.DSN = func(context.Context) (string, error) { return "", errors.New(secret) } }, CodeConfig},
		"empty dsn":      {func(d *LambdaDeps) { d.DSN = func(context.Context) (string, error) { return "", nil } }, CodeConfig},
		"open fails": {func(d *LambdaDeps) {
			d.open = func(context.Context, string) (store, func(), error) { return nil, nil, errors.New(secret) }
		}, CodeMigrate},
	}
	for name, c := range cases {
		b := testBackend(t, newFake(), c.mutate)
		_, err := b.Up(context.Background(), "", false)
		var ae *ActionError
		if !errors.As(err, &ae) || ae.Code != c.code || strings.Contains(ae.Error(), "hunter2") || strings.Contains(ae.Error(), "internal") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestBackendLockHeldAnswersMigrationLocked(t *testing.T) {
	st := newFake()
	release, err := st.Lock(context.Background(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	b := testBackend(t, st, nil)
	_, err = b.Up(context.Background(), "", false)
	var ae *ActionError
	if !errors.As(err, &ae) || ae.Code != CodeLocked || !errors.Is(err, ErrLockTimeout) || len(st.applied) != 0 {
		t.Fatalf("%v", err)
	}
	if err := b.Bootstrap(context.Background()); !errors.As(err, &ae) || ae.Code != CodeLocked {
		t.Fatalf("bootstrap: %v", err)
	}
}

func TestBackendStepFailureShowsTheSqlstateOnly(t *testing.T) {
	st := newFake()
	st.failOn = 20260301000000
	_, err := testBackend(t, st, nil).Up(context.Background(), "", false)
	var ae *ActionError
	if !errors.As(err, &ae) || ae.Code != CodeMigrate || !strings.Contains(ae.Msg, "sqlstate 42601") {
		t.Fatalf("%v", err)
	}
}

func TestBackendRolesNeedsABootstrapPrincipalAndFailsClosed(t *testing.T) {
	var ae *ActionError
	if err := testBackend(t, newFake(), nil).Roles(context.Background()); !errors.As(err, &ae) || ae.Code != CodeConfig {
		t.Fatalf("%v", err)
	}
	b := testBackend(t, newFake(), func(d *LambdaDeps) {
		d.BootstrapDSN = func(context.Context) (string, error) { return "postgres://boot@h/db", nil }
		d.IAM = true
	})
	err := b.Roles(context.Background())
	if !errors.As(err, &ae) || ae.Code != CodeRoles || !errors.Is(err, ErrRolesIAM) {
		t.Fatalf("DB_AUTH=iam is still refused: %v", err)
	}
	b = testBackend(t, newFake(), func(d *LambdaDeps) {
		d.BootstrapDSN = func(context.Context) (string, error) { return "", errors.New("password=hunter2") }
	})
	if err := b.Roles(context.Background()); !errors.As(err, &ae) || strings.Contains(ae.Error(), "hunter2") {
		t.Fatalf("%v", err)
	}
}
