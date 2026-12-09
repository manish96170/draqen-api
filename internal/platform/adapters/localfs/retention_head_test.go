package localfs

import (
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// These tests record what the best-effort retention does today. Whether a past date should be refused, clamped or accepted is an owner
// decision; a change of behaviour must change these tests on purpose.

func TestRetainUntilNotAfterNowIsInvalidAndStoresNothing(t *testing.T) {
	s, _, _ := newStore(t)
	for name, at := range map[string]time.Time{"past": t0.Add(-time.Hour), "now": t0, "one nanosecond ago": t0.Add(-time.Nanosecond)} {
		_, err := s.Put(bg, objectstore.Files, "a", strings.NewReader("x"), objectstore.PutOpts{RetainUntil: at})
		if ports.KindOf(err) != ports.KindInvalid {
			t.Fatalf("%s: got %v", name, err)
		}
		if _, err := s.Head(bg, objectstore.Files, "a"); ports.KindOf(err) != ports.KindNotFound {
			t.Fatalf("%s: a refused put stored data: %v", name, err)
		}
	}
}

func TestPastRetainUntilKeepsExistingObjectAndItsRetention(t *testing.T) {
	s, _, _ := newStore(t)
	putS(t, s, "a", "v1", objectstore.PutOpts{RetainUntil: t0.Add(time.Hour)})
	_, err := s.Put(bg, objectstore.Files, "a", strings.NewReader("v2"), objectstore.PutOpts{RetainUntil: t0.Add(-time.Hour)})
	if ports.KindOf(err) != ports.KindInvalid {
		t.Fatalf("got %v", err)
	}
	in, err := s.Head(bg, objectstore.Files, "a")
	if err != nil || !in.RetainUntil.Equal(t0.Add(time.Hour)) || getS(t, s, "a") != "v1" {
		t.Fatalf("existing object changed: %+v %v", in, err)
	}
}

func TestDisabledRetentionRefusesAPastDateAsUnsupportedNotInvalid(t *testing.T) {
	s, _, _ := newStore(t, func(c *Config) { c.BestEffortRetention = false })
	_, err := s.Put(bg, objectstore.Files, "a", strings.NewReader("x"), objectstore.PutOpts{RetainUntil: t0.Add(-time.Hour)})
	if ports.KindOf(err) != ports.KindUnsupported {
		t.Fatalf("got %v", err)
	}
}

func TestHeadReportsRetainUntilInUTCAndPutReturnsTheSame(t *testing.T) {
	s, _, _ := newStore(t)
	until := t0.Add(90 * time.Minute).In(time.FixedZone("x", 5*3600+1800)).Add(123 * time.Nanosecond)
	put := putS(t, s, "a", "v1", objectstore.PutOpts{RetainUntil: until})
	head, err := s.Head(bg, objectstore.Files, "a")
	if err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]objectstore.Info{"put": put, "head": head} {
		if !in.RetainUntil.Equal(until) || in.RetainUntil.Location() != time.UTC {
			t.Errorf("%s: RetainUntil %v (%v), want %v in UTC", name, in.RetainUntil, in.RetainUntil.Location(), until)
		}
	}
}

func TestHeadOfAnObjectWithoutRetentionHasNoDate(t *testing.T) {
	s, _, _ := newStore(t)
	putS(t, s, "a", "v1", objectstore.PutOpts{})
	if in, err := s.Head(bg, objectstore.Files, "a"); err != nil || !in.RetainUntil.IsZero() {
		t.Fatalf("%+v %v", in, err)
	}
}

func TestHeadStillReportsAnExpiredDateAndTheLockEndsExactlyAtIt(t *testing.T) {
	s, clk, _ := newStore(t)
	until := t0.Add(time.Minute)
	putS(t, s, "a", "v1", objectstore.PutOpts{RetainUntil: until})
	clk.Advance(time.Minute - time.Nanosecond)
	if err := s.Delete(bg, objectstore.Files, "a"); ports.KindOf(err) != ports.KindConflict {
		t.Fatalf("delete one nanosecond before the date: %v", err)
	}
	clk.Advance(time.Nanosecond)
	in, err := s.Head(bg, objectstore.Files, "a")
	if err != nil || !in.RetainUntil.Equal(until) {
		t.Fatalf("an expired date is still reported: %+v %v", in, err)
	}
	if err := s.Delete(bg, objectstore.Files, "a"); err != nil {
		t.Fatalf("delete at the date: %v", err)
	}
	if _, err := s.Head(bg, objectstore.Files, "a"); ports.KindOf(err) != ports.KindNotFound {
		t.Fatal(err)
	}
}

func TestOverwriteAfterExpiryDropsTheOldDate(t *testing.T) {
	s, clk, _ := newStore(t)
	putS(t, s, "a", "v1", objectstore.PutOpts{RetainUntil: t0.Add(time.Minute)})
	clk.Advance(time.Hour)
	putS(t, s, "a", "v2", objectstore.PutOpts{})
	if in, err := s.Head(bg, objectstore.Files, "a"); err != nil || !in.RetainUntil.IsZero() {
		t.Fatalf("%+v %v", in, err)
	}
}
