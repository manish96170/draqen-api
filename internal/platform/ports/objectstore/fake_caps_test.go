package objectstore

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports"
)

func TestKnownCapsMatchSpec(t *testing.T) {
	want := "presign_post presign_put conditional_put object_lock versioning lifecycle_expiry multipart server_side_encryption event_notifications range_get"
	var got []string
	for _, c := range KnownCaps() {
		got = append(got, string(c))
	}
	if strings.Join(got, " ") != want {
		t.Fatalf("got %v", got)
	}
	if err := FullCaps().Validate(KnownCaps(), nil); err != nil {
		t.Fatal(err)
	}
}

func TestNewFakeRejectsCapsItCannotHonour(t *testing.T) {
	for _, c := range []ports.Cap{CapVersioning, CapMultipart, CapEventNotifications, "typo"} {
		if _, err := NewFake(clock.Fake(t0), ports.NewCaps([]ports.Cap{c}, nil)); !errors.Is(err, ports.ErrInvalid) {
			t.Errorf("%s accepted", c)
		}
	}
	if _, err := NewFake(nil, FullCaps()); err == nil {
		t.Fatal("nil clock accepted")
	}
}

func TestMissingCapabilitiesAreUnsupportedNotIgnored(t *testing.T) {
	f, _ := newFake(t, ports.NewCaps(nil, nil))
	ctx := context.Background()
	future := t0.Add(time.Hour)
	for name, o := range map[string]PutOpts{"conditional": {IfNoneMatch: true}, "lock": {RetainUntil: future}, "sse": {SSE: "x"}} {
		if _, err := f.Put(ctx, Files, "k", strings.NewReader("x"), o); !errors.Is(err, ports.ErrUnsupported) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := f.Head(ctx, Files, "k"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("a rejected put must store nothing: %v", err)
	}
	put(t, f, Files, "k", "abc", PutOpts{})
	for name, o := range map[string]GetOpts{"range": {Range: &Range{0, 1}}, "version": {VersionID: "v1"}} {
		if _, _, err := f.Get(ctx, Files, "k", o); !errors.Is(err, ports.ErrUnsupported) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRangeGet(t *testing.T) {
	f, _ := newFake(t, FullCaps())
	put(t, f, Files, "k", "0123456789", PutOpts{})
	for _, tc := range []struct {
		r    Range
		want string
	}{{Range{2, 4}, "234"}, {Range{7, -1}, "789"}, {Range{8, 99}, "89"}} {
		rc, _, err := f.Get(context.Background(), Files, "k", GetOpts{Range: &tc.r})
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := io.ReadAll(rc); string(b) != tc.want {
			t.Errorf("%+v: %q", tc.r, b)
		}
	}
	for _, r := range []Range{{-1, 2}, {5, 2}, {20, -1}} {
		if _, _, err := f.Get(context.Background(), Files, "k", GetOpts{Range: &r}); !errors.Is(err, ports.ErrInvalid) {
			t.Errorf("%+v accepted", r)
		}
	}
}

func TestConditionalPutAndObjectLock(t *testing.T) {
	f, clk := newFake(t, FullCaps())
	ctx := context.Background()
	put(t, f, Audit, "anchor/1", "a", PutOpts{IfNoneMatch: true, RetainUntil: t0.Add(time.Hour)})
	if _, err := f.Put(ctx, Audit, "anchor/1", strings.NewReader("b"), PutOpts{IfNoneMatch: true}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("second conditional put: %v", err)
	}
	if err := f.Delete(ctx, Audit, "anchor/1"); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("delete locked: %v", err)
	}
	if _, err := f.Put(ctx, Audit, "anchor/1", strings.NewReader("b"), PutOpts{}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("overwrite locked: %v", err)
	}
	if _, err := f.Put(ctx, Audit, "x", strings.NewReader("b"), PutOpts{RetainUntil: t0}); !errors.Is(err, ports.ErrInvalid) {
		t.Fatalf("past RetainUntil: %v", err)
	}
	clk.Advance(2 * time.Hour)
	if err := f.Delete(ctx, Audit, "anchor/1"); err != nil {
		t.Fatalf("delete after retention: %v", err)
	}
}

func TestCancelledContextAndProbe(t *testing.T) {
	f, _ := newFake(t, FullCaps())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.Head(ctx, Files, "k"); !errors.Is(err, ports.ErrTimeout) {
		t.Fatalf("got %v", err)
	}
	boom := &ports.Error{Kind: ports.KindUnavailable, Port: "objectstore", Op: "Probe"}
	f.SetProbeError(boom)
	if err := ports.ProbeWithin(context.Background(), f); !errors.Is(err, ports.ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
	if !ports.ValidProvider(f.Provider()) {
		t.Fatal("provider name")
	}
}
