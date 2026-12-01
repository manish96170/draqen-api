//go:build dbtest

package security

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestR2Coverage(t *testing.T) {
	_, e := newEnv(t, testkit.Options{})
	r := runSuite(context.Background(), e)
	tabs, err := loadCatalog(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	var parents []string
	var sel, noSel int
	for _, tab := range tabs {
		if !tab.Tenant {
			continue
		}
		if tab.Part {
			if tab.Sel {
				sel++
			} else {
				noSel++
			}
			continue
		}
		parents = append(parents, fmt.Sprintf("%s(sel=%v,ins=%v,upd=%v,del=%v)", tab.full(), tab.Sel, tab.Ins, tab.Upd, tab.Del))
	}
	t.Logf("%s parents=%v partition select=%d no-select=%d", r, parents, sel, noSel)
}

func TestR2Copy(t *testing.T) {
	_, e := newEnv(t, testkit.Options{})
	r := runSuite(context.Background(), e)
	var out bytes.Buffer
	err := inTx(e.pool, wsB, false, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Conn().PgConn().CopyTo(ctx, &out, `COPY public.workspace_sync TO STDOUT`)
		return err
	})
	t.Logf("suite=%s copy-to err=%s output=%q", r, state(err), out.String())
	if err != nil || strings.Contains(out.String(), wsA) || !strings.Contains(out.String(), wsB) {
		t.Error("COPY TO RLS failed")
	}
	err = inTx(e.pool, wsB, false, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Conn().PgConn().CopyFrom(ctx, strings.NewReader(wsA+"\n"), `COPY public.workspace_sync (workspace_id) FROM STDIN`)
		return err
	})
	t.Logf("COPY FROM sqlstate=%s", state(err))
	if err == nil {
		t.Error("COPY FROM accepted on RLS table")
	}
}

func TestR2ExemptTenantID(t *testing.T) {
	_, e := newEnv(t, testkit.Options{})
	exempt["outside.hidden"] = "reviewed exception"
	approvals["exempt:outside.hidden"] = approval{"test", "2099-01-01", "id:uuid,tenant_id:uuid", stillHolds}
	defer delete(exempt, "outside.hidden")
	defer delete(approvals, "exempt:outside.hidden")
	if err := e.owner(`CREATE SCHEMA outside; GRANT USAGE ON SCHEMA outside TO draqen_app; CREATE TABLE outside.hidden (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), tenant_id uuid NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	r := runSuite(context.Background(), e)
	err := inTx(e.pool, wsA, true, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO outside.hidden (tenant_id) VALUES ($1)`, wsA)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	n, err := count(e, wsB, `SELECT count(*) FROM outside.hidden WHERE tenant_id=$1`, wsA)
	t.Logf("suite=%s failures=%v B reads A tenant_id row=%d state=%s", r, r.fails, n, state(err))
	if n == 0 || err != nil {
		t.Fatal("exempt table leak not demonstrated")
	}
	if !strings.Contains(strings.Join(r.fails, "\n"), "outside.hidden: exempt relation has a tenant-looking column tenant_id") {
		t.Error("suite accepted exempt tenant_id leak")
	}
}

func TestR2MisalignedFK(t *testing.T) {
	_, e := newEnv(t, testkit.Options{})
	sql := `CREATE TABLE public.fk_parent (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), workspace_id uuid NOT NULL, other_id uuid NOT NULL, UNIQUE(other_id,workspace_id)); CREATE TABLE public.fk_child (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), workspace_id uuid NOT NULL, parent_ws uuid, FOREIGN KEY (workspace_id,parent_ws) REFERENCES public.fk_parent(other_id,workspace_id)); ALTER TABLE public.fk_parent ENABLE ROW LEVEL SECURITY; ALTER TABLE public.fk_parent FORCE ROW LEVEL SECURITY; ALTER TABLE public.fk_child ENABLE ROW LEVEL SECURITY; ALTER TABLE public.fk_child FORCE ROW LEVEL SECURITY; CREATE POLICY p ON public.fk_parent USING (` + using + `) WITH CHECK (` + using + `); CREATE POLICY p ON public.fk_child USING (` + using + `) WITH CHECK (` + using + `)`
	if err := e.owner(sql); err != nil {
		t.Fatal(err)
	}
	r := runSuite(context.Background(), e)
	err := inTx(e.pool, wsA, true, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO public.fk_parent (workspace_id,other_id) VALUES ($1,$2)`, wsA, wsB)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = inTx(e.pool, wsB, true, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO public.fk_child (workspace_id,parent_ws) VALUES ($1,$2)`, wsB, wsA)
		return err
	})
	t.Logf("suite=%s failures=%v cross-tenant reference err=%v", r, r.fails, err)
	if err != nil {
		t.Fatal(fmt.Errorf("FK exploit did not work: %w", err))
	}
	if len(r.fails) == 0 {
		t.Error("suite accepted misaligned workspace FK")
	}
}
