//go:build dbtest

package security

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// teams, issue_shares, issues and comments are real tables since F02-48 and F04-U50, so the sample module uses other names
var moduleTables = []string{"squads", "tickets", "notes", "ticket_links"}

// moduleSQL is the sample module (the shape of the U11 fixture tables): declared owner DDL; rows are created through the app role only.
func moduleSQL() string {
	var b strings.Builder
	for _, n := range moduleTables {
		b.WriteString(`CREATE TABLE public.` + n + ` (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), workspace_id uuid NOT NULL, title text NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now());
ALTER TABLE public.` + n + ` ENABLE ROW LEVEL SECURITY; ALTER TABLE public.` + n + ` FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON public.` + n + ` USING (` + using + `) WITH CHECK (` + using + `);
`)
	}
	return b.String()
}

type world struct {
	e      env
	idA    map[string]string
	idB    map[string]string
	titleB map[string]string
}

func newWorld(t *testing.T) world {
	_, e := newEnv(t, testkit.Options{OwnerSQL: moduleSQL()})
	w := world{e: e, idA: map[string]string{}, idB: map[string]string{}, titleB: map[string]string{}}
	for _, n := range moduleTables {
		for ws, ids := range map[string]map[string]string{wsA: w.idA, wsB: w.idB} {
			id := uuid.NewString()
			title := "t-" + n + "-" + ws[:2]
			err := inTx(e.pool, ws, true, func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `INSERT INTO public.`+n+` (id, workspace_id, title) VALUES ($1, $2, $3)`, id, ws, title)
				return err
			})
			if err != nil {
				t.Fatalf("seed %s (%s)", n, state(err))
			}
			ids[n] = id
			if ws == wsB {
				w.titleB[n] = title
			}
		}
	}
	return w
}

func TestSuiteCoversModuleTables(t *testing.T) {
	w := newWorld(t)
	r := runSuite(context.Background(), w.e)
	for _, f := range r.fails {
		t.Error(f)
	}
	t.Logf("with the sample module: %s", r)
}

func sprintfTable(q, table string) string { return strings.Replace(q, "%s", table, 1) }
