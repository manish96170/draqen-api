package partitions

import (
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

var t0 = time.Date(2026, 12, 9, 10, 30, 0, 0, time.FixedZone("x", 3600))

func TestDailySpansCoverExactlyThirtyDays(t *testing.T) {
	tb := Table{"outbox", ClassS, Daily}
	now := clock.Fake(t0).Now()
	sp := tb.Spans(now)
	if len(sp) != 31 || sp[0].Name != "outbox_2026_12_09" || sp[30].Name != "outbox_2027_01_08" {
		t.Fatalf("spans = %d, first %s, last %s", len(sp), sp[0].Name, sp[len(sp)-1].Name)
	}
	if !sp[30].From.Before(now.AddDate(0, 0, 30)) || sp[30].To.Before(now.AddDate(0, 0, 30)) {
		t.Fatalf("the last span %v does not contain now + 30 days", sp[30])
	}
	for i := 1; i < len(sp); i++ {
		if !sp[i].From.Equal(sp[i-1].To) {
			t.Fatalf("gap or overlap between %s and %s", sp[i-1].Name, sp[i].Name)
		}
	}
}

func TestHorizonBoundaryIsInclusive(t *testing.T) {
	tb := Table{"outbox", ClassS, Daily}
	midnight := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	if sp := tb.Spans(midnight); len(sp) != 31 || sp[30].Name != "outbox_2027_01_08" {
		t.Fatalf("midnight: %d spans, last %s", len(sp), sp[len(sp)-1].Name)
	}
	if sp := tb.Spans(midnight.Add(-time.Nanosecond)); len(sp) != 31 || sp[0].Name != "outbox_2026_12_08" {
		t.Fatalf("one nanosecond before midnight: first %s, %d spans", sp[0].Name, len(sp))
	}
}

func TestMonthlySpansReachThreeMonthsAhead(t *testing.T) {
	tb := Table{"change_log", ClassS, Monthly}
	sp := tb.Spans(time.Date(2026, 11, 30, 23, 0, 0, 0, time.UTC))
	var names []string
	for _, s := range sp {
		names = append(names, s.Name)
	}
	want := []string{"change_log_2026_11", "change_log_2026_12", "change_log_2027_01", "change_log_2027_02"}
	if len(names) != len(want) {
		t.Fatalf("names = %v", names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("names = %v, want %v", names, want)
		}
	}
	if !sp[3].To.Equal(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("last bound %v", sp[3].To)
	}
}

func TestBuildReadsClassAndPeriodFromTheNewestPartition(t *testing.T) {
	d0 := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	m0 := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		classes  []string
		from, to time.Time
		want     Period
		bad      bool
	}{
		{"daily", []string{"S"}, d0, d0.AddDate(0, 0, 1), Daily, false},
		{"monthly", []string{"L"}, m0, m0.AddDate(0, 1, 0), Monthly, false},
		{"two classes", []string{"M", "S"}, d0, d0.AddDate(0, 0, 1), "", true},
		{"no class", nil, d0, d0.AddDate(0, 0, 1), "", true},
		{"unknown class", []string{"X"}, d0, d0.AddDate(0, 0, 1), "", true},
		{"week", []string{"S"}, d0, d0.AddDate(0, 0, 7), "", true},
		{"unaligned month", []string{"S"}, m0.AddDate(0, 0, 3), m0.AddDate(0, 1, 3), "", true},
	}
	for _, c := range cases {
		got, err := build("outbox", c.classes, c.from, c.to)
		if (err != nil) != c.bad || (!c.bad && (got.Period != c.want || string(got.Class) != c.classes[0])) {
			t.Errorf("%s: %+v, %v", c.name, got, err)
		}
	}
	if _, err := build("Outbox; DROP", []string{"S"}, d0, d0.AddDate(0, 0, 1)); err == nil {
		t.Error("an unsafe table name was accepted")
	}
}

func TestClassValidity(t *testing.T) {
	if !(Class("S").Valid() && Class("M").Valid() && Class("L").Valid()) || Class("").Valid() || Class("s").Valid() {
		t.Fatal("class validity")
	}
}
