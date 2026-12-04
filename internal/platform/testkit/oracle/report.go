package oracle

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/bits"
	"slices"
	"strings"
	"time"
)

// Kind names what differed between a hidden and an absent resource (or before and after a hidden fixture).
type Kind string

const (
	KindStatus  Kind = "status"
	KindBody    Kind = "body"
	KindSize    Kind = "size-class"
	KindHeader  Kind = "header"
	KindTiming  Kind = "timing-class"
	KindCount   Kind = "count"
	KindGroup   Kind = "group-count"
	KindOrder   Kind = "sort-order"
	KindCursor  Kind = "cursor"
	KindMoved   Kind = "moved_to"
	KindFixture Kind = "fixture"
	KindError   Kind = "request-error"
	KindEmpty   Kind = "empty-registry"
	KindReal    Kind = "no-real-endpoint"
)

// Finding is one difference. Soft findings (timing without Options.StrictTiming) are reported but do not fail the run. Detail never carries a
// response body, only lengths and offsets, so a leak is not copied into a log.
type Finding struct {
	Endpoint string
	Kind     Kind
	Detail   string
	Soft     bool
}

// Report is the outcome of Run. Compared counts endpoints whose hidden and absent responses were really compared.
type Report struct {
	Compared  int
	Synthetic int
	Findings  []Finding
}

// Failed reports whether any hard finding exists.
func (r Report) Failed() bool {
	for _, f := range r.Findings {
		if !f.Soft {
			return true
		}
	}
	return false
}

// Has reports whether a hard finding of the kind exists (for the self-tests).
func (r Report) Has(k Kind) bool {
	for _, f := range r.Findings {
		if f.Kind == k && !f.Soft {
			return true
		}
	}
	return false
}

// Err is nil for a clean run, else an error listing every hard finding.
func (r Report) Err() error {
	if !r.Failed() {
		return nil
	}
	var b strings.Builder
	for _, f := range r.Findings {
		if !f.Soft {
			fmt.Fprintf(&b, "\n  %s: %s: %s", f.Endpoint, f.Kind, f.Detail)
		}
	}
	return errors.New("visibility oracle failed:" + b.String())
}

// String prints the count of endpoints compared (a suite that compared nothing must say so) and every finding.
func (r Report) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "oracle: compared %d endpoints (%d synthetic, %d real), %d findings", r.Compared, r.Synthetic, r.Compared-r.Synthetic, len(r.Findings))
	for _, f := range r.Findings {
		soft := ""
		if f.Soft {
			soft = " (soft)"
		}
		fmt.Fprintf(&b, "\n  %s: %s%s: %s", f.Endpoint, f.Kind, soft, f.Detail)
	}
	return b.String()
}

// timingClass is a power-of-two bucket of milliseconds (0 below 1 ms); the classes are coarse so a noisy clock does not flake.
func timingClass(d time.Duration) int { return bits.Len64(uint64(max(d/time.Millisecond, 0))) }

// CompareTiming flags hidden and absent medians more than one class apart; latency is a class, not a hard gate, so the finding is soft
// unless strict.
func CompareTiming(name string, hidden, absent time.Duration, strict bool) []Finding {
	h, a := timingClass(hidden), timingClass(absent)
	if h-a > 1 || a-h > 1 {
		return []Finding{{Endpoint: name, Kind: KindTiming, Soft: !strict, Detail: fmt.Sprintf("hidden class %d, absent class %d", h, a)}}
	}
	return nil
}

func timed(ctx context.Context, do Doer, r Request, now func() time.Time) (Response, time.Duration, error) {
	in := Request{Method: r.Method, Path: r.Path, Header: r.Header.Clone(), Body: bytes.Clone(r.Body)}
	t := now()
	resp, err := do(ctx, in)
	d := now().Sub(t)
	return copyResponse(resp), d, err
}

func median(d []time.Duration) time.Duration {
	s := slices.Clone(d)
	slices.Sort(s)
	return s[len(s)/2]
}
