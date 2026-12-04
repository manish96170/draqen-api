//go:build dbtest

package eventqueue_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// U85-R2-03. The partition drop job of consumer_inbox (system.partitions, F00-U67) is not implemented on this branch's main: the package
// internal/platform/partition holds only its doc.go and the seed row of the job is text. So the retention guarantee cannot be tested against the job
// itself; this test pins the property any drop rule must have for the 48 hour window to hold, on daily range partitions and both claim paths:
// a partition may be dropped only when its UPPER bound is at least retention (48 h) old. Dropping by the lower bound (a partition that merely started
// 48 h ago) removes claims that are still inside the window, and the redelivery then runs twice.
var inboxAges = []time.Duration{47*time.Hour + 59*time.Minute, 47*time.Hour + 30*time.Minute, 47 * time.Hour, 40 * time.Hour, 36 * time.Hour}

func TestInboxClaimsSurviveTheDropRuleButNotALowerBoundRule(t *testing.T) {
	for _, c := range []struct {
		name  string
		bound string // the partition column the rule compares with now() - 48 hours
		lost  bool
	}{{"upper bound (range_to)", "to", false}, {"lower bound (range_from)", "from", true}} {
		t.Run(c.name, func(t *testing.T) {
			e := startPG(t)
			ctx, d := context.Background(), e.open(t)
			now := scalar[time.Time](t, e.admin, "SELECT date_trunc('hour', now())") // instant of the partition set; claims below use real now()
			for _, q := range []string{`DO $$ DECLARE r record; BEGIN FOR r IN SELECT c.oid::regclass AS t FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid
 WHERE i.inhparent = 'consumer_inbox'::regclass AND c.relname <> 'consumer_inbox_default' LOOP EXECUTE 'DROP TABLE ' || r.t; END LOOP; END $$`, "DELETE FROM partition_registry WHERE parent_table = 'consumer_inbox'"} {
				if _, err := e.admin.Exec(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
			type part struct {
				name     string
				from, to time.Time
			}
			var parts []part
			for i := -5; i <= 2; i++ {
				day := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, i)
				p := part{fmt.Sprintf("consumer_inbox_t%d", i+5), day, day.AddDate(0, 0, 1)}
				if _, err := e.admin.Exec(ctx, fmt.Sprintf("CREATE TABLE %s PARTITION OF consumer_inbox FOR VALUES FROM ('%s') TO ('%s')", p.name, p.from.Format(time.RFC3339), p.to.Format(time.RFC3339))); err != nil {
					t.Fatal(err)
				}
				parts = append(parts, p)
			}
			ws, ids := uuid.New(), map[time.Duration]uuid.UUID{}
			for _, a := range inboxAges {
				ids[a] = uuid.New()
				e.age(t, ws, "c", ids[a], a)
				e.age(t, uuid.Nil, "c", ids[a], a)
			}
			cutoff := scalar[time.Time](t, e.admin, "SELECT now() - interval '48 hours'")
			for _, p := range parts {
				if b := map[string]time.Time{"to": p.to, "from": p.from}[c.bound]; !b.After(cutoff) {
					if _, err := e.admin.Exec(ctx, "DROP TABLE "+p.name); err != nil {
						t.Fatal(err)
					}
				}
			}
			lost := 0
			for _, a := range inboxAges {
				for _, o := range []db.TxOptions{{Workspace: ws}, {System: true}} {
					if first, err := claim(d, o, "c", ids[a], nil); err != nil {
						t.Fatal(err)
					} else if first {
						lost++
						t.Logf("claim aged %s was dropped (system=%v)", a, o.System)
					}
				}
			}
			if (lost > 0) != c.lost {
				t.Fatalf("%s: %d claims lost, want lost=%v", c.name, lost, c.lost)
			}
		})
	}
}
