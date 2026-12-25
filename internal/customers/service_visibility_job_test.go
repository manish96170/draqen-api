package customers

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

type jobStore struct {
	cur        Customer
	rows       []FlipRow
	gone       bool
	sides      []VisSide
	restricted int
}

func (s *jobStore) LockShare(context.Context, db.Querier, uuid.UUID, uuid.UUID) (Customer, error) {
	if s.gone {
		return Customer{}, NotFound()
	}
	return s.cur, nil
}

func (s *jobStore) FlipPage(_ context.Context, _ db.Querier, _, _, after uuid.UUID, limit int, from, to VisSide) ([]FlipRow, error) {
	s.sides = append(s.sides, from, to)
	var out []FlipRow
	for _, r := range s.rows {
		if r.ID.String() > after.String() && len(out) < limit {
			out = append(out, r)
		}
	}
	return out, nil
}

type fakeCompiler struct {
	calls   int
	filters []string
}

type tagFrag string

func (t tagFrag) Write(*sqlb.Builder) string { return string(t) }

func (f *fakeCompiler) Fragment(_ context.Context, _ db.Querier, _ uuid.UUID, filter json.RawMessage, _ string) (sqlb.Fragment, error) {
	f.calls++
	f.filters = append(f.filters, string(filter))
	return tagFrag(filter), nil
}

func (s *jobStore) CountRestricted(context.Context, db.Querier, uuid.UUID, uuid.UUID) (int, error) {
	return s.restricted, nil
}

func jobRows(n int, flip func(i int) bool) []FlipRow {
	out := make([]FlipRow, n)
	for i := range out {
		id := uuid.UUID{byte((i + 1) >> 8), byte(i + 1)}
		out[i] = FlipRow{ID: id, Before: true, After: !flip(i)}
	}
	return out
}

func runJob(t *testing.T, j VisibilityJob, p VisibilityPayload) ([][]events.Event, int, error) {
	t.Helper()
	raw, _ := json.Marshal(p)
	var pages [][]events.Event
	beats := 0
	j.DB = &testkit.DB{}
	j.Emit = func(_ context.Context, _ db.Tx, evs []events.Event) error { pages = append(pages, evs); return nil }
	err := j.Run(context.Background(), jobs.Run{Workspace: uuid.New(), Payload: raw, Progress: func(int, int) { beats++ }})
	return pages, beats, err
}

func TestVisibilityJobEmitsOnlyFlippedIssuesPerPageAndRenewsTheClaim(t *testing.T) {
	cid, label := uuid.New(), uuid.New()
	st := &jobStore{cur: Customer{ID: cid, HideLabelID: &label}, rows: jobRows(25, func(i int) bool { return i%2 == 0 })}
	pages, beats, err := runJob(t, VisibilityJob{Store: st, Batch: 10}, VisibilityPayload{CustomerID: cid, Version: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 3 || beats != 2 {
		t.Fatalf("pages %d beats %d, want 3 pages and a renewal per full page", len(pages), beats)
	}
	n := 0
	for _, p := range pages {
		n += len(p)
	}
	if n != 13 {
		t.Fatalf("emitted %d, want the 13 flipped of 25", n)
	}
}

func TestVisibilityJobCausesAndKeys(t *testing.T) {
	cid, label := uuid.New(), uuid.New()
	rows := []FlipRow{{ID: uuid.UUID{1}, Before: true, After: false, HiddenAfter: true}, {ID: uuid.UUID{2}, Before: false, After: true}, {ID: uuid.UUID{3}, Before: true, After: true}}
	st := &jobStore{cur: Customer{ID: cid, HideLabelID: &label}, rows: rows}
	pages, _, err := runJob(t, VisibilityJob{Store: st}, VisibilityPayload{CustomerID: cid, Version: 7})
	if err != nil || len(pages) != 1 || len(pages[0]) != 2 {
		t.Fatalf("%v %d", err, len(pages))
	}
	a, b := pages[0][0], pages[0][1]
	if a.Payload.(map[string]any)["cause"] != CauseHideLabel || b.Payload.(map[string]any)["cause"] != CauseCustomerFilter {
		t.Fatalf("causes %v %v", a.Payload, b.Payload)
	}
	if a.IdempotencyKey == b.IdempotencyKey || !slices.Contains(a.Suppress, "notifications") || a.Audience.Customers[0] != cid {
		t.Fatalf("keys %q %q", a.IdempotencyKey, b.IdempotencyKey)
	}
	again, _, _ := runJob(t, VisibilityJob{Store: st}, VisibilityPayload{CustomerID: cid, Version: 7})
	if again[0][0].IdempotencyKey != a.IdempotencyKey {
		t.Fatal("a re-run changed the idempotency key")
	}
}

func TestVisibilityJobReadsTheCurrentRowNotThePayload(t *testing.T) {
	cid := uuid.New()
	f := &fakeCompiler{}
	// the current row has a filter; the payload (stale, newer save pending) names no previous filter and a bogus version
	st := &jobStore{cur: Customer{ID: cid, VisibilityFilter: json.RawMessage(`{"schema_version":1,"filter":{"priority":{"eq":1}}}`)}, rows: jobRows(3, func(int) bool { return true })}
	pages, _, err := runJob(t, VisibilityJob{Store: st, Compiler: f}, VisibilityPayload{CustomerID: cid, FilterVersion: 99, Version: 1})
	if err != nil || f.calls != 1 || len(pages) != 1 || len(pages[0]) != 3 {
		t.Fatalf("%v compile calls %d", err, f.calls)
	}
}

func TestVisibilityJobNoDiffNoGoneAndFailClosed(t *testing.T) {
	cid := uuid.New()
	same := &jobStore{cur: Customer{ID: cid}, rows: jobRows(3, func(int) bool { return true })}
	if pages, _, err := runJob(t, VisibilityJob{Store: same}, VisibilityPayload{CustomerID: cid, Previous: VisibilitySettings{AssigneeDisplay: strp("hidden")}}); err != nil || len(pages) != 0 || len(same.sides) != 0 {
		t.Fatalf("a mode or display only save scanned issues: %v", err)
	}
	if pages, _, err := runJob(t, VisibilityJob{Store: &jobStore{gone: true}}, VisibilityPayload{CustomerID: cid}); err != nil || len(pages) != 0 {
		t.Fatalf("a deleted customer: %v", err)
	}
	filt := &jobStore{cur: Customer{ID: cid, VisibilityFilter: json.RawMessage(`{"schema_version":1,"filter":{}}`)}, rows: jobRows(1, func(int) bool { return true })}
	if pages, _, err := runJob(t, VisibilityJob{Store: filt}, VisibilityPayload{CustomerID: cid}); !errors.Is(err, ErrNoFilterCompiler) || len(pages) != 0 {
		t.Fatalf("a filter without a compiler: %v", err)
	}
}

func TestVisibilityJobStopsOnALostClaimAndBadPayload(t *testing.T) {
	cid, label := uuid.New(), uuid.New()
	st := &jobStore{cur: Customer{ID: cid, HideLabelID: &label}, rows: jobRows(30, func(int) bool { return true })}
	ctx, cancel := context.WithCancel(context.Background())
	pages := 0
	j := VisibilityJob{DB: &testkit.DB{}, Store: st, Batch: 10, Emit: func(context.Context, db.Tx, []events.Event) error { pages++; return nil },
		AfterPage: func(int) error { cancel(); return nil }}
	raw, _ := json.Marshal(VisibilityPayload{CustomerID: cid})
	if err := j.Run(ctx, jobs.Run{Workspace: uuid.New(), Payload: raw}); !errors.Is(err, context.Canceled) || pages != 1 {
		t.Fatalf("a cancelled claim wrote %d pages: %v", pages, err)
	}
	if err := (VisibilityJob{DB: &testkit.DB{}}).Run(context.Background(), jobs.Run{Workspace: uuid.New(), Payload: []byte(`{}`)}); !errors.Is(err, ErrBadVisibilityJob) {
		t.Fatalf("empty payload: %v", err)
	}
}

func strp(s string) *string { return &s }
