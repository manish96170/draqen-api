package localfs

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func retention(t *testing.T, s objectstore.Store, clk *clock.FakeClock) {
	putS(t, s, "r", "a", objectstore.PutOpts{RetainUntil: t0.Add(time.Hour)})
	_, err := s.Put(bg, objectstore.Files, "r", strings.NewReader("b"), objectstore.PutOpts{})
	kind(t, err, ports.KindConflict)
	kind(t, s.Delete(bg, objectstore.Files, "r"), ports.KindConflict)
	_, err = s.Put(bg, objectstore.Files, "x", strings.NewReader("b"), objectstore.PutOpts{RetainUntil: t0})
	kind(t, err, ports.KindInvalid)
	if h, err := s.Head(bg, objectstore.Files, "r"); err != nil || !h.RetainUntil.Equal(t0.Add(time.Hour)) {
		t.Fatalf("%+v %v", h, err)
	}
	clk.Advance(2 * time.Hour)
	if err := s.Delete(bg, objectstore.Files, "r"); err != nil {
		t.Fatal(err)
	}
}

func ranges(t *testing.T, s objectstore.Store, _ *clock.FakeClock) {
	putS(t, s, "k", "0123456789", objectstore.PutOpts{})
	for _, tc := range []struct {
		r    objectstore.Range
		want string
	}{{objectstore.Range{Start: 2, End: 4}, "234"}, {objectstore.Range{Start: 7, End: -1}, "789"}, {objectstore.Range{Start: 8, End: 99}, "89"}} {
		rc, _, err := s.Get(bg, objectstore.Files, "k", objectstore.GetOpts{Range: &tc.r})
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := io.ReadAll(rc); string(b) != tc.want {
			t.Errorf("%+v: %q", tc.r, b)
		}
		_ = rc.Close()
	}
	for _, r := range []objectstore.Range{{Start: -1, End: 2}, {Start: 5, End: 2}, {Start: 20, End: -1}} {
		_, _, err := s.Get(bg, objectstore.Files, "k", objectstore.GetOpts{Range: &r})
		kind(t, err, ports.KindInvalid)
	}
}

func list(t *testing.T, s objectstore.Store, _ *clock.FakeClock) {
	for i := 0; i < 7; i++ {
		putS(t, s, fmt.Sprintf("p/%02d", i), "x", objectstore.PutOpts{})
	}
	putS(t, s, "q/1", "x", objectstore.PutOpts{})
	var got []string
	after := ""
	for {
		page, next, err := s.List(bg, objectstore.Files, "p/", after, 3)
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range page {
			got = append(got, in.Key)
		}
		if next == "" {
			break
		}
		after = next
	}
	if strings.Join(got, ",") != "p/00,p/01,p/02,p/03,p/04,p/05,p/06" {
		t.Fatalf("%v", got)
	}
	for _, l := range []int{0, objectstore.MaxListLimit + 1} {
		_, _, err := s.List(bg, objectstore.Files, "", "", l)
		kind(t, err, ports.KindInvalid)
	}
}
