package customers

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// A new table version re-converts every row once (rows at the old version are not at the current one).
func TestRebaseFollowsANewVersion(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 5)
	tableOf(t, f, "USD", map[string]string{"EUR": "0.9", "JPY": "150", "KWD": "0.3", "GBP": "0.8"})
	j := rebaseJob(t, f, 100)
	_ = j.Run(context.Background(), jobs.Run{Workspace: wsRebase})
	tableOf(t, f, "USD", map[string]string{"EUR": "0.5", "JPY": "150", "KWD": "0.3", "GBP": "0.8"})
	_ = j.Run(context.Background(), jobs.Run{Workspace: wsRebase})
	for _, c := range f.live() {
		if want := 2; c.Touched != want {
			t.Errorf("%s written %d times, want %d", c.Cur, c.Touched, want)
		}
		if *c.Ver != f.Stored.Table.Version() {
			t.Errorf("%s not at the current version", c.Cur)
		}
	}
}

func TestRebaseBaseChangeConvertsToTheNewBase(t *testing.T) {
	f := newFakeFX("EUR")
	f.Custs = []*fakeCust{{ID: uuid.New(), ARR: i64(11000), Cur: "USD"}, {ID: uuid.New(), ARR: i64(5000), Cur: "EUR"}}
	tableOf(t, f, "EUR", map[string]string{"USD": "1.1"})
	if err := rebaseJob(t, f, 0).Run(context.Background(), jobs.Run{Workspace: wsRebase}); err != nil {
		t.Fatal(err)
	}
	if *f.Custs[0].Base != 10000 || *f.Custs[1].Base != 5000 {
		t.Fatalf("%d %d", *f.Custs[0].Base, *f.Custs[1].Base)
	}
}

// RULE-56: one notice per 24 h, whatever the number of runs inside the window; one more after the window.
func TestMissingRateNoticeIsDeduplicated(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 10)
	tableOf(t, f, "USD", map[string]string{"EUR": "0.9"}) // JPY, KWD, GBP missing
	j := rebaseJob(t, f, 0)
	run := jobs.Run{Workspace: wsRebase}
	for i := 0; i < 3; i++ {
		if err := j.Run(context.Background(), run); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.Notices) != 1 || f.Notices[0] != FXNoticeKey(wsRebase) {
		t.Fatalf("notices %v", f.Notices)
	}
	f.Now = f.Now.Add(23*time.Hour + 59*time.Minute)
	_ = j.Run(context.Background(), run)
	if len(f.Notices) != 1 {
		t.Fatalf("inside the window: %v", f.Notices)
	}
	f.Now = f.Now.Add(2 * time.Minute)
	_ = j.Run(context.Background(), run)
	if len(f.Notices) != 2 {
		t.Fatalf("after 24 h: %v", f.Notices)
	}
}

func TestNoNoticeWhenEveryRateExists(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 10)
	tableOf(t, f, "USD", map[string]string{"EUR": "0.9", "JPY": "150", "KWD": "0.3", "GBP": "0.8"})
	_ = rebaseJob(t, f, 0).Run(context.Background(), jobs.Run{Workspace: wsRebase})
	if len(f.Notices) != 0 {
		t.Fatalf("%v", f.Notices)
	}
}

func TestNoticeKeyNamesTheWorkspaceOnly(t *testing.T) {
	a, b := FXNoticeKey(uuid.New()), FXNoticeKey(uuid.New())
	if a == b || !strings.HasPrefix(a, "customers.fx_missing:") {
		t.Fatal(a, b)
	}
}

func TestRebaseQueuesTheFollowUpsOfRule57(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 3)
	tableOf(t, f, "USD", map[string]string{"EUR": "0.9", "JPY": "150", "KWD": "0.3", "GBP": "0.8"})
	j := rebaseJob(t, f, 0)
	_ = j.Run(context.Background(), jobs.Run{Workspace: wsRebase})
	if len(f.Enqueued) != 1 || !strings.HasPrefix(f.Enqueued[0], DemandReconcileKind+"|") {
		t.Fatalf("health off: %v", f.Enqueued)
	}
	f.Enqueued, f.Health = nil, true
	_ = j.Run(context.Background(), jobs.Run{Workspace: wsRebase})
	if len(f.Enqueued) != 2 || !strings.HasPrefix(f.Enqueued[1], HealthRecomputeKind+"|") {
		t.Fatalf("health on: %v", f.Enqueued)
	}
	if f.Enqueued[0] != DemandReconcileKind+"|"+DemandReconcileKind+":"+RebaseDedupeKey(wsRebase, f.Stored.Version) {
		t.Fatalf("dedupe key %s", f.Enqueued[0])
	}
}

func TestRebaseRegistersItsKind(t *testing.T) {
	r := &recReg{}
	rebaseJob(t, newFakeFX("USD"), 0).Register(r)
	if len(r.kinds) != 1 || r.kinds[0] != "customer.arr_rebase" {
		t.Fatalf("%v", r.kinds)
	}
}

type recReg struct{ kinds []string }
