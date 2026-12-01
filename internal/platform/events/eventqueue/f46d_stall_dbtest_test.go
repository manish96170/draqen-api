//go:build dbtest

package eventqueue_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// A restrictive policy on outbox for SELECT, UPDATE or ALL hides the tenant rows from the relay and from the lag query: it would report an empty queue
// and no lag while tenant events stay unrelayed. Only the INSERT pin may be restrictive on outbox for the system role.
func TestRestrictiveReadPolicyOnOutboxStallsTheRelaySilently(t *testing.T) {
	for name, c := range map[string]struct {
		sql  string
		hide bool // the policy makes the system role see no tenant row (an UPDATE policy instead makes the mark touch no row)
	}{
		"FOR ALL":    {`DROP POLICY system_insert_nil_only ON outbox; CREATE POLICY system_insert_nil_only ON outbox AS RESTRICTIVE FOR ALL TO draqen_system USING (workspace_id IS NULL)`, true},
		"FOR SELECT": {`CREATE POLICY hide ON outbox AS RESTRICTIVE FOR SELECT TO draqen_system USING (workspace_id IS NULL)`, true},
		"FOR UPDATE": {`CREATE POLICY hide ON outbox AS RESTRICTIVE FOR UPDATE TO draqen_system USING (workspace_id IS NULL)`, false},
	} {
		e := startPG(t)
		seed(t, e.admin, uuid.New(), 1, 3, "events-rules")
		if _, err := e.admin.Exec(context.Background(), c.sql); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		sys, err := pgx.Connect(context.Background(), e.sys)
		if err != nil {
			t.Fatal(err)
		}
		var seen int
		if err := sys.QueryRow(context.Background(), `SELECT count(*) FROM outbox WHERE relayed_at IS NULL`).Scan(&seen); err != nil || c.hide && seen != 0 {
			t.Fatalf("%s: the system role still sees %d tenant rows, the stall is not reproduced (%v)", name, seen, err)
		}
		_ = sys.Close(context.Background())
		if err := check(t, e); !errors.Is(err, events.ErrRoleContract) {
			t.Errorf("%s: the contract accepted a policy that hides tenant rows: %v", name, err)
		}
		p := &recPub{}
		r := newRelayDB(t, e.open(t), p, nil)
		if n, err := r.Sweep(context.Background(), 0); !errors.Is(err, events.ErrRoleContract) || n != 0 {
			t.Errorf("%s: Sweep reported %d rows, err %v: it must refuse admission, not look empty", name, n, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second) // an accepted contract would make Run loop and report nothing
		if err := r.Run(ctx); !errors.Is(err, events.ErrRoleContract) {
			t.Errorf("%s: Run did not refuse admission: %v", name, err)
		}
		cancel()
		if scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NULL") != 3 || p.n() != 0 {
			t.Errorf("%s: a refused relay did work", name)
		}
	}
}

func TestContractRefusesWidenedInboxAndOutboxPolicies(t *testing.T) {
	for name, sql := range map[string]string{
		"definer inbox policy":       `CREATE POLICY wide ON consumer_inbox FOR ALL TO draqen_definer USING (true) WITH CHECK (true)`,
		"public inbox policy":        `CREATE POLICY wide ON consumer_inbox FOR ALL TO PUBLIC USING (true) WITH CHECK (true)`,
		"public outbox policy":       `CREATE POLICY wide ON outbox FOR ALL TO PUBLIC USING (true) WITH CHECK (true)`,
		"restrictive pin widened":    `ALTER POLICY system_nil_only ON consumer_inbox USING (true) WITH CHECK (true)`,
		"restrictive insert widened": `ALTER POLICY system_insert_nil_only ON outbox WITH CHECK (true)`,
	} {
		e := startPG(t)
		if _, err := e.admin.Exec(context.Background(), sql); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := check(t, e); !errors.Is(err, events.ErrRoleContract) {
			t.Errorf("%s: contract accepted it: %v", name, err)
		}
	}
}
