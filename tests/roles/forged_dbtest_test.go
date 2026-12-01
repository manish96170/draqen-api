//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// F1: the context is the app.workspace_id setting, a bug guard and not an authentication boundary (data-model 01 3.0.1). A session that forges it reads
// what the ws_isolation policy of every tenant table already lets it read, and the two definer functions answer for that workspace only: never for
// another workspace and never for an instance row. Authenticated tenant binding is deferred (proposal awaiting the owner); this test makes any change deliberate.
func TestForgedContextIsNoStrongerThanWsIsolation(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	aID, aAt := relayRow(t, e, wsA, "{events-rules}")
	bID, bAt := relayRow(t, e, wsB, "{events-rules}")
	nID, nAt := relayRow(t, e, nil, "{events-config}")
	app := e.conn(t, "draqen_app", "draqen")
	if _, err := app.Exec(ctx, `SELECT set_config('app.workspace_id', $1, false)`, wsB.String()); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = app.Exec(ctx, `RESET app.workspace_id`) }()
	var own, other int
	if err := app.QueryRow(ctx, `SELECT count(*) FILTER (WHERE workspace_id = $1), count(*) FILTER (WHERE workspace_id = $2) FROM change_log`, wsB, wsA).Scan(&own, &other); err != nil || own != 1 || other != 0 {
		t.Fatalf("ws_isolation under a forged context: own %d other %d %v", own, other, err)
	}
	for _, c := range []struct {
		name, id string
		at       any
		want     int
	}{{"the forged workspace's row", bID, bAt, 1}, {"another workspace's row", aID, aAt, 0}, {"an instance row", nID, nAt, 0}} {
		var n int
		if err := app.QueryRow(ctx, `SELECT count(*) FROM ops.read_outbox_envelope($1::uuid, $2)`, c.id, c.at).Scan(&n); err != nil || n != c.want {
			t.Errorf("%s: %d rows, want %d (%v)", c.name, n, c.want, err)
		}
	}
	ev := uuid.New()
	var first bool
	if err := app.QueryRow(ctx, `SELECT ops.claim_consumer_inbox('forged', $1)`, ev).Scan(&first); err != nil || !first {
		t.Fatal(first, err)
	}
	var ws uuid.UUID
	if err := e.conn(t, "postgres", "draqen").QueryRow(ctx, `SELECT workspace_id FROM consumer_inbox WHERE event_id = $1`, ev).Scan(&ws); err != nil || ws != wsB {
		t.Fatalf("the claim of a forged context lands in the forged workspace only: %v %v", ws, err)
	}
}
