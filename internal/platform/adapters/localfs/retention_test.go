package localfs

import (
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func TestRetentionIsRefusedUnlessBestEffortIsEnabled(t *testing.T) {
	s, _, _ := newStore(t, func(c *Config) { c.BestEffortRetention = false })
	_, err := s.Put(bg, objectstore.Audit, "a", strings.NewReader("x"), objectstore.PutOpts{RetainUntil: t0.Add(time.Hour)})
	if ports.KindOf(err) != ports.KindUnsupported {
		t.Fatalf("got %v", err)
	}
	if _, err := s.Head(bg, objectstore.Audit, "a"); ports.KindOf(err) != ports.KindNotFound {
		t.Fatalf("a refused put stored data: %v", err)
	}
}

func TestBestEffortRetentionIsNeverAdvertisedAsObjectLock(t *testing.T) {
	s, _, _ := newStore(t)
	if s.Caps().Has(objectstore.CapObjectLock) || s.Caps().Has(objectstore.CapVersioning) {
		t.Fatal("localfs must not report lock or versioning")
	}
}

func TestRetainedObjectCannotBeReplacedOrDeletedUntilTheDate(t *testing.T) {
	s, clk, _ := newStore(t)
	putS(t, s, "a", "v1", objectstore.PutOpts{RetainUntil: t0.Add(time.Minute)})
	for _, o := range []objectstore.PutOpts{{}, {IfNoneMatch: true}, {RetainUntil: t0.Add(time.Hour)}} {
		if _, err := s.Put(bg, objectstore.Files, "a", strings.NewReader("v2"), o); ports.KindOf(err) != ports.KindConflict {
			t.Fatalf("%+v: %v", o, err)
		}
	}
	if err := s.Delete(bg, objectstore.Files, "a"); ports.KindOf(err) != ports.KindConflict {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	putS(t, s, "a", "v2", objectstore.PutOpts{})
	if getS(t, s, "a") != "v2" {
		t.Fatal("overwrite after expiry")
	}
}
