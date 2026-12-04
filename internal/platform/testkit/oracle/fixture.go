package oracle

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Dimension is one thing a list endpoint shows; every dimension must be observed or declared not applicable with a reason.
type Dimension string

const (
	DimCounts  Dimension = "counts"
	DimGroups  Dimension = "groups"
	DimOrder   Dimension = "order"
	DimCursors Dimension = "cursors"
	DimMovedTo Dimension = "moved_to"
)

var dimensions = []Dimension{DimCounts, DimGroups, DimOrder, DimCursors, DimMovedTo}

// Observation is what a list or count endpoint shows an actor who must not see the hidden resource. A nil field means "not observed"; an
// empty non-nil field is a legitimately empty result.
type Observation struct {
	Counts  map[string]int
	Groups  map[string]map[string]int
	Order   []string
	Cursors []string
	MovedTo map[string]string
}

const idToken = "{id}"

// Fixture describes one hidden resource. Op is one operation and actor (method, path, headers, body) with idToken where the id goes; the
// hidden and absent requests are built from it, so they differ only in the id. Reset restores the state without the hidden resource and
// runs before and after every run. Hide creates the resource with the given id and Exists is the privileged check (not through the API under
// test) for the given id; the harness calls both with the very ids it puts in the requests, and re-checks Exists before every pair. The
// callbacks stay a trusted boundary: a Hide or Exists that lies defeats the oracle. Register stores a frozen copy of the fixture.
type Fixture struct {
	Op                 Request
	HiddenID, AbsentID string
	Reset              func(ctx context.Context) error
	Hide               func(ctx context.Context, id string) error
	Exists             func(ctx context.Context, id string) (bool, error)
	Observe            func(ctx context.Context) (Observation, error)
	NotApplicable      map[Dimension]string
}

func (f *Fixture) validate() error {
	switch {
	case f.Reset == nil || f.Hide == nil || f.Observe == nil || f.Exists == nil:
		return fmt.Errorf("fixture needs Reset, Hide, Observe and Exists")
	case f.Op.Method == "" || !strings.HasPrefix(f.Op.Path, "/"):
		return fmt.Errorf("fixture needs an operation with a method and a path")
	case !strings.Contains(f.Op.Path, idToken) && !bytes.Contains(f.Op.Body, []byte(idToken)):
		return fmt.Errorf("operation carries no %s placeholder", idToken)
	case f.HiddenID == "" || f.AbsentID == "" || f.HiddenID == f.AbsentID:
		return fmt.Errorf("hidden and absent ids must be set and differ")
	}
	if len(f.NotApplicable) >= len(dimensions) {
		return fmt.Errorf("at least one dimension must be observed; all are declared not applicable")
	}
	for d, why := range f.NotApplicable {
		if why == "" || !slices.Contains(dimensions, d) {
			return fmt.Errorf("not-applicable dimension %q needs a known name and a reason", d)
		}
	}
	return nil
}

// freeze copies the configuration so later changes by the caller cannot reach a registered fixture.
func (f *Fixture) freeze() *Fixture {
	c := *f
	c.Op.Header = f.Op.Header.Clone()
	c.Op.Body = bytes.Clone(f.Op.Body)
	c.NotApplicable = maps.Clone(f.NotApplicable)
	return &c
}

func (f *Fixture) requests() (hidden, absent Request) {
	build := func(id string) Request {
		r := f.Op
		r.Path = strings.ReplaceAll(r.Path, idToken, id)
		r.Body = bytes.ReplaceAll(r.Body, []byte(idToken), []byte(id))
		r.Header = f.Op.Header.Clone()
		return r
	}
	return build(f.HiddenID), build(f.AbsentID)
}

// snapshot deep-copies an observation (nil stays nil) so a shared map or slice cannot change the before-state.
func snapshot(o Observation) Observation {
	s := Observation{Counts: maps.Clone(o.Counts), Order: slices.Clone(o.Order), Cursors: slices.Clone(o.Cursors), MovedTo: maps.Clone(o.MovedTo)}
	if o.Groups != nil {
		s.Groups = make(map[string]map[string]int, len(o.Groups))
		for k, v := range o.Groups {
			s.Groups[k] = maps.Clone(v)
		}
	}
	return s
}

// coverage fails closed: a dimension is observed (non-nil) or declared not applicable, never silently omitted.
func (f *Fixture) coverage(o Observation) error {
	present := map[Dimension]bool{DimCounts: o.Counts != nil, DimGroups: o.Groups != nil, DimOrder: o.Order != nil, DimCursors: o.Cursors != nil, DimMovedTo: o.MovedTo != nil}
	for _, d := range dimensions {
		_, na := f.NotApplicable[d]
		if present[d] == na {
			return fmt.Errorf("dimension %s must be observed or declared not applicable, not both or neither", d)
		}
	}
	return nil
}
