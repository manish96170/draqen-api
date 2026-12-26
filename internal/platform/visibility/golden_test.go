package visibility

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

var update = flag.Bool("update", false, "rewrite testdata/golden.txt")

var aliases = map[Entity]string{"issue": "i", "comment": "c", "project": "p", "customer": "cu"}

func newTestComposer(t testing.TB, w *world, mode string, extra ...LayerProvider) (Composer, *clock.FakeClock) {
	t.Helper()
	clk := clock.Fake(t0)
	ps := append([]LayerProvider{NewL1Teams(&visLoader{world: w}, nil), NewL1cOrg(nil), NewL2MemberType(nil, fakeFilter{}, fakeSrc(mode)), NewL3Permission(nil), fakeL1b{}}, extra...)
	return NewComposerWith(authzOf(t, w, clk), Options{Clock: clk}, ps...), clk
}

func compose(t testing.TB, c Composer, a archetype, q *fakeQ, e Entity, pin uuid.UUID) (Composed, error) {
	t.Helper()
	d, _ := DefaultRegistry().Get(e)
	return c.Compose(txCtx(q, usr(a.n), epA), q, Request{Actor: a.actor(), Atom: d.Atom, Entity: e, Alias: aliases[e], Mode: List, PinTeam: pin})
}

func goldenText(t *testing.T) string {
	var sb strings.Builder
	w := newWorld(archetypes())
	c, _ := newTestComposer(t, w, "org")
	for _, a := range archetypes() {
		for _, e := range DefaultRegistry().Entities() {
			q := &fakeQ{teams: baseTeams()}
			got, err := compose(t, c, a, q, e, uuid.Nil)
			fmt.Fprintf(&sb, "## %s / %s\n", a.name, e)
			if err != nil {
				fmt.Fprintf(&sb, "error: %v\n\n", err)
				continue
			}
			sql, args := toSQL(t, got)
			fmt.Fprintf(&sb, "deny_all=%v override=%q\n%s\nargs=%v\n\n", got.DenyAll(), got.OverrideCol(), sql, args)
		}
	}
	return sb.String()
}

func TestGoldenSQL(t *testing.T) {
	got := goldenText(t)
	if *update {
		if err := os.WriteFile("testdata/golden.txt", []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/golden.txt")
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Fatalf("composed SQL differs from testdata/golden.txt; run with -update and review the diff")
	}
}
