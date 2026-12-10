//go:build dbtest

package roles

import (
	"context"
	"sync"
	"testing"
)

func TestConfigBumpConcurrent(t *testing.T) {
	e := setup(t)
	seedEpochs(t, e)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		c, err := pgxApp(e, t)
		if err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				tx, err := c.Begin(context.Background())
				if err == nil {
					_, err = tx.Exec(context.Background(), `SELECT app.set_context($1, NULL, 'internal', 'user')`, wsA)
				}
				if err == nil {
					_, err = tx.Exec(context.Background(), `SELECT config.bump($1, 'workflow')`, wsA)
				}
				if err != nil {
					errs <- err
					return
				}
				if err = tx.Commit(context.Background()); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if got := epochs(t, e, wsA)["workflow"]; got != 81 {
		t.Errorf("workflow_epoch %d, want 81 (no lost update)", got)
	}
}

// The function is SECURITY INVOKER, executable by draqen_app only, and a swapped kind mapping is found by the kind check.
func TestConfigBumpGrantsAndMutation(t *testing.T) {
	e := setup(t)
	seedEpochs(t, e)
	if got := column(t, e, `SELECT p.prosecdef::text || '|' || coalesce((SELECT string_agg(coalesce(r.rolname, 'PUBLIC'), ',' ORDER BY coalesce(r.rolname, 'PUBLIC')) FROM aclexplode(p.proacl) x LEFT JOIN pg_roles r ON r.oid = x.grantee WHERE x.grantee <> p.proowner), '')
	  FROM pg_proc p WHERE p.oid = 'config.bump(uuid,text)'::regprocedure`); len(got) != 1 || got[0] != "false|draqen_app" {
		t.Errorf("bump: %v", got)
	}
	for _, r := range []string{"draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_definer"} {
		if got := column(t, e, `SELECT has_function_privilege($1, 'config.bump(uuid,text)', 'EXECUTE')::text`, r); got[0] != "false" {
			t.Errorf("%s can execute config.bump", r)
		}
	}
	su := e.conn(t, "postgres", "draqen")
	if _, err := su.Exec(context.Background(), `CREATE OR REPLACE FUNCTION config.bump(ws uuid, kind text) RETURNS void LANGUAGE sql AS $$ UPDATE public.config_epochs SET workflow_epoch = workflow_epoch + 1 WHERE workspace_id = ws AND kind = 'fields' $$`); err != nil {
		t.Fatal(err)
	}
	if len(bumpKindProblems(t, e)) == 0 {
		t.Error("a wrong kind mapping was not caught")
	}
}
