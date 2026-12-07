package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"io"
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

func putSpill(t *testing.T, st *objectstore.Fake, ws uuid.UUID, name string, body []byte) string {
	t.Helper()
	key := events.SpillPrefix(ws) + "2026-01-02/" + name + ".json"
	if _, err := st.Put(context.Background(), objectstore.Files, key, bytes.NewReader(body), objectstore.PutOpts{}); err != nil {
		t.Fatal(err)
	}
	return key
}

func sized(n int) []byte {
	head, tail := `{"v":1,"p":"`, `"}`
	return []byte(head + strings.Repeat("a", n-len(head)-len(tail)) + tail)
}

// bodyStore serves one body for any Get: the Fake store caps an object at 16 MiB, below the spill limit.
type bodyStore struct {
	objectstore.Store
	body []byte
}

func (b bodyStore) Get(context.Context, objectstore.Bucket, string, objectstore.GetOpts) (io.ReadCloser, objectstore.Info, error) {
	return io.NopCloser(bytes.NewReader(b.body)), objectstore.Info{}, nil
}

func TestSpillResolverAcceptsTheEmitterMaximumAndRefusesMoreAsPermanent(t *testing.T) {
	ws := uuid.New()
	key := events.SpillPrefix(ws) + "2026-01-02/e.json"
	got, err := NewSpillResolver(bodyStore{body: sized(events.MaxSpillBytes)})(context.Background(), ws, key)
	if err != nil || len(got) != events.MaxSpillBytes {
		t.Fatalf("exactly the maximum: %d %v", len(got), err)
	}
	_, err = NewSpillResolver(bodyStore{body: sized(events.MaxSpillBytes + 1)})(context.Background(), ws, key)
	if !errors.Is(err, events.ErrPayloadTooLarge) || !errors.Is(err, events.ErrPayloadGone) {
		t.Fatalf("above the maximum: %v", err)
	}
}

func TestSpillResolverRefusesInvalidJSONAsPermanent(t *testing.T) {
	st, ws := spillStore(t), uuid.New()
	for name, body := range map[string]string{"truncated": `{"v":1,"p":`, "text": "not json", "trailing": `{"v":1} x`} {
		k := putSpill(t, st, ws, name, []byte(body))
		if _, err := NewSpillResolver(st)(context.Background(), ws, k); !errors.Is(err, events.ErrPayloadCorrupt) || !errors.Is(err, events.ErrPayloadGone) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
