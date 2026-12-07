package bootstrap

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func spillStore(t *testing.T) *objectstore.Fake {
	t.Helper()
	f, err := objectstore.NewFake(clock.System(), objectstore.FullCaps())
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestSpillResolverReadsThePayloadOfTheWorkspace(t *testing.T) {
	st, ws := spillStore(t), uuid.New()
	key := events.SpillPrefix(ws) + "2026-01-02/e1.json"
	if _, err := st.Put(context.Background(), objectstore.Files, key, strings.NewReader(`{"v":1,"big":"x"}`), objectstore.PutOpts{}); err != nil {
		t.Fatal(err)
	}
	got, err := NewSpillResolver(st)(context.Background(), ws, key)
	if err != nil || string(got) != `{"v":1,"big":"x"}` {
		t.Fatalf("%s %v", got, err)
	}
}

func TestSpillResolverRefusesForeignOrMissingReferencesAsPermanent(t *testing.T) {
	st, ws, other := spillStore(t), uuid.New(), uuid.New()
	foreign := events.SpillPrefix(other) + "2026-01-02/e1.json"
	if _, err := st.Put(context.Background(), objectstore.Files, foreign, strings.NewReader(`{"v":1}`), objectstore.PutOpts{}); err != nil {
		t.Fatal(err)
	}
	res := NewSpillResolver(st)
	for name, ref := range map[string]string{"another workspace": foreign, "outside prefix": "other/key.json", "empty": "",
		"gone": events.SpillPrefix(ws) + "2026-01-02/none.json", "dot segment": events.SpillPrefix(ws) + "../x"} {
		if _, err := res(context.Background(), ws, ref); !errors.Is(err, events.ErrPayloadGone) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := res(context.Background(), uuid.Nil, events.SpillPrefix(uuid.Nil)+"k"); !errors.Is(err, events.ErrPayloadGone) {
		t.Errorf("nil workspace: %v", err)
	}
}

func TestSpillResolverIsNilWithoutAStore(t *testing.T) {
	if NewSpillResolver(nil) != nil {
		t.Fatal("a nil store must leave the dispatcher without a resolver (spilled deliveries are retried)")
	}
}
