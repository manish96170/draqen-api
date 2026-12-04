package segment

import (
	"errors"
	"runtime"
	"strings"
	"testing"
)

func TestPlainCaseTolerance(t *testing.T) {
	for in, w := range map[string]want{
		"\u27e6P3\u27e7":   {'p', 3, Atom, true},
		"\u27e6 G1 \u27e7": {'g', 1, Atom, true},
		"\u27e6/ R2\u27e7": {'r', 2, Close, true},
		"\u27e6R2\u27e7":   {'r', 2, Open, true},
		"\u27e6/ G1\u27e7": {'g', 1, Close, false},
	} {
		got := mustScan(t, in)
		if len(got) != 1 || got[0].Kind != w.kind || got[0].N != w.n || got[0].Role != w.role || got[0].Valid != w.ok {
			t.Errorf("Scan(%q) = %+v, want %+v", in, got, w)
		}
	}
	got := mustScan(t, "\u27e6p3\u27e7 \u27e6G99\u27e7")
	if len(got) != 2 || got[1].ID() != "g99" {
		t.Errorf("uppercase hallucinated token escaped: %+v", got)
	}
}

func TestKindlessIsSurfacedAsInvalid(t *testing.T) {
	for _, in := range []string{"\u27e6 7 \u27e7", "\u27e6/ 2\u27e7"} {
		got := mustScan(t, in)
		if len(got) != 1 || got[0].Valid || got[0].Kind != 0 {
			t.Errorf("Scan(%q) = %+v, want one invalid kindless token", in, got)
		}
	}
}

func allocOf(f func()) uint64 {
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	f()
	runtime.ReadMemStats(&b)
	return b.TotalAlloc - a.TotalAlloc
}

func TestScanLimits(t *testing.T) {
	huge := strings.Repeat("\u27e6p1\u27e7", 500000)
	if d := allocOf(func() {
		if _, err := Scan(huge); !errors.Is(err, ErrScanTooLarge) {
			t.Errorf("err = %v", err)
		}
	}); d > 1<<20 {
		t.Errorf("oversized input allocated %d bytes", d)
	}
	atLimit := strings.Repeat("\u27e6p1\u27e7", MaxScanTokens)
	base := allocOf(func() {
		if ts, err := Scan(atLimit); err != nil || len(ts) != MaxScanTokens {
			t.Errorf("exactly the limit must pass: %d %v", len(ts), err)
		}
	})
	dense := strings.Repeat("\u27e6p1\u27e7", 100000)
	d := allocOf(func() {
		if _, err := Scan(dense); !errors.Is(err, ErrScanTooManyTok) {
			t.Errorf("err = %v", err)
		}
	})
	if d > 2*base+(1<<20) {
		t.Errorf("token bomb allocated %d bytes, a scan at the limit %d", d, base)
	}
	if _, err := Scan(strings.Repeat("a", MaxScanBytes)); err != nil {
		t.Errorf("exactly MaxScanBytes must pass: %v", err)
	}
	if _, err := Scan(strings.Repeat("a", MaxScanBytes+1)); !errors.Is(err, ErrScanTooLarge) {
		t.Errorf("one byte over must fail: %v", err)
	}
}
