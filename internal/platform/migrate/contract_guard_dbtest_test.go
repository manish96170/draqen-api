//go:build dbtest

package migrate

import (
	"context"
	"errors"
	"testing"
	"time"
)

func contractFiles() map[string]string {
	return map[string]string{
		"issues/20260301000000_t.sql":          up("issues", "expand", ""),
		"issues/20260401000000_d.contract.sql": "-- +module: issues\n-- +phase: contract\n-- +depends: issues@20260301000000\n-- +goose Up\nDROP TABLE issues_t;\n",
	}
}

func TestContractGuardOnPostgresRefusesThenAllows(t *testing.T) {
	dsn := startPG(t)
	st, c := openStore(t, dsn)
	files := contractFiles()
	r, _ := New(st, platformTree(t, files), Options{Release: "1.0.0"})
	if _, err := r.Up(context.Background()); err != nil {
		t.Fatal(err)
	}
	check := func() ContractReport {
		g, _ := New(st, platformTree(t, files), Options{Release: "1.2.0"})
		rep, err := g.CheckContract(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}
	if rep := check(); rep.Allowed || rep.Files[0].Code != GateReleaseUnknown {
		t.Fatalf("no release row: %+v", rep)
	}
	_, _ = c.Exec(context.Background(), `INSERT INTO platform.app_releases VALUES ('1.2.0', now(), 'abc', '1.0.0')`)
	if rep := check(); rep.Allowed || rep.Files[0].Code != GateExpandTooRecent {
		t.Fatalf("min equals the expand release: %+v", rep)
	}
	if n := count(t, c, `SELECT count(*) FROM information_schema.tables WHERE table_name = 'issues_t'`); n != 1 {
		t.Fatal("the guard must not run the contract file")
	}
	_, _ = c.Exec(context.Background(), `UPDATE platform.app_releases SET min_compatible_release = '1.1.0'`)
	if rep := check(); !rep.Allowed || !rep.Files[0].Allowed || rep.MinCompatible != "1.1.0" {
		t.Fatalf("%+v", rep)
	}
	if n := count(t, c, `SELECT count(*) FROM information_schema.tables WHERE table_name = 'issues_t'`); n != 1 {
		t.Fatal("check-contract changed the schema")
	}
}

func TestUpActionRefusesContractBeforeApplyingAnythingThenRunsItWhenAllowed(t *testing.T) {
	dsn := startPG(t)
	st, c := openStore(t, dsn)
	files := contractFiles()
	r, _ := New(st, platformTree(t, files), Options{Release: "1.0.0"})
	if _, err := r.Up(context.Background()); err != nil {
		t.Fatal(err)
	}
	dir := writeFiles(t, platformTree(t, files))
	b := pgBackend(t, dsn, dir, time.Second)
	h := Handler{B: b}
	var ae *ActionError
	if _, err := h.Handle(context.Background(), ActionEvent{Action: "up", AllowContract: true, Release: "1.2.0"}); !errors.As(err, &ae) || ae.Code != CodeContractBlocked {
		t.Fatalf("%v", err)
	}
	if n := count(t, c, `SELECT count(*) FROM information_schema.tables WHERE table_name = 'issues_t'`); n != 1 {
		t.Fatal("a refused run dropped the table")
	}
	_, _ = c.Exec(context.Background(), `INSERT INTO platform.app_releases VALUES ('1.2.0', now(), 'abc', '1.1.0')`)
	res, err := h.Handle(context.Background(), ActionEvent{Action: "up", AllowContract: true, Release: "1.2.0"})
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Phase != Contract {
		t.Fatalf("%+v %v", res, err)
	}
	if n := count(t, c, `SELECT count(*) FROM information_schema.tables WHERE table_name = 'issues_t'`); n != 0 {
		t.Fatal("the contract file did not run")
	}
}

func TestStatusAndBootstrapActionsOnPostgres(t *testing.T) {
	dsn := startPG(t)
	_, c := openStore(t, dsn)
	b := pgBackend(t, dsn, writeTree(t), time.Second)
	h := Handler{B: b}
	res, err := h.Handle(context.Background(), ActionEvent{Action: "status"})
	if err != nil || len(res.Status) != 4 || res.Status[0].State != "pending" {
		t.Fatalf("%+v %v", res, err)
	}
	for range 2 {
		if _, err := h.Handle(context.Background(), ActionEvent{Action: "bootstrap"}); err != nil {
			t.Fatalf("bootstrap must be idempotent: %v", err)
		}
	}
	if n := count(t, c, `SELECT count(*) FROM platform.schema_migrations`); n != 0 {
		t.Fatalf("bootstrap must not apply files (%d)", n)
	}
	if _, err := h.Handle(context.Background(), ActionEvent{Action: "up"}); err != nil {
		t.Fatal(err)
	}
	if res, err = h.Handle(context.Background(), ActionEvent{Action: "status"}); err != nil || res.Status[0].State != "applied" {
		t.Fatalf("%+v %v", res, err)
	}
}
