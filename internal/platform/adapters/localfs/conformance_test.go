package localfs

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// The cases below run against the localfs adapter and against objectstore.Fake, the port's reference, so both must agree. The S3 adapter
// has its own suite in awssdk; the shared I49 suite does not exist yet and these cases are meant to move into it.
type maker func(t *testing.T) (objectstore.Store, *clock.FakeClock)

func makers() map[string]maker {
	return map[string]maker{
		"localfs": func(t *testing.T) (objectstore.Store, *clock.FakeClock) { s, c, _ := newStore(t); return s, c },
		"fake": func(t *testing.T) (objectstore.Store, *clock.FakeClock) {
			c := clock.Fake(t0)
			caps := ports.NewCaps([]ports.Cap{objectstore.CapConditionalPut, objectstore.CapObjectLock, objectstore.CapRangeGet}, nil)
			f, err := objectstore.NewFake(c, caps)
			if err != nil {
				t.Fatal(err)
			}
			return f, c
		},
	}
}

func kind(t *testing.T, err error, want ports.Kind) {
	t.Helper()
	if ports.KindOf(err) != want {
		t.Fatalf("got %v, want kind %s", err, want)
	}
}

func TestConformance(t *testing.T) {
	for mn, mk := range makers() {
		for cn, c := range cases() {
			t.Run(mn+"/"+cn, func(t *testing.T) { s, clk := mk(t); c(t, s, clk) })
		}
	}
}
