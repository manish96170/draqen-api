package tenantkms

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports/keybox"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

var (
	wsA = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	wsB = uuid.MustParse("22222222-2222-2222-2222-222222222222")
)

const sharedKEK = "kek-shared"

type rig struct {
	svc   *Service
	box   *keybox.Fake
	store *MemStore
	clk   *clock.FakeClock
}

func newRig(t *testing.T, mut ...func(*Config)) *rig {
	t.Helper()
	box, err := keybox.NewFake(sharedKEK, "kek-cmk")
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{box: box, store: &MemStore{}, clk: clock.Fake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))}
	cfg := Config{Box: box, Store: r.store, Clock: r.clk, SharedKEK: sharedKEK}
	for _, m := range mut {
		m(&cfg)
	}
	if r.svc, err = New(cfg); err != nil {
		t.Fatal(err)
	}
	return r
}

func place(ws uuid.UUID) tenancy.Placement {
	return tenancy.Placement{WorkspaceID: ws, KMSMode: "shared_kek", Epoch: 1}
}
