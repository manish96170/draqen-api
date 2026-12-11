package partitions

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestBuildDefaultOnlyPeriod(t *testing.T) {
	cases := []struct {
		periods []string
		want    Period
		fail    bool
	}{
		{nil, Monthly, false},
		{[]string{"month"}, Monthly, false},
		{[]string{"day"}, Daily, false},
		{[]string{"day", "month"}, "", true},
		{[]string{"week"}, "", true},
	}
	for _, c := range cases {
		got, err := buildDefaultOnly("issue_events", []string{"L"}, c.periods)
		if (err != nil) != c.fail || (!c.fail && (got.Period != c.want || got.Class != ClassL)) {
			t.Errorf("periods %v: got %+v, err %v", c.periods, got, err)
		}
	}
	if _, err := buildDefaultOnly("Bad;name", []string{"S"}, nil); err == nil {
		t.Error("an unsafe name was accepted")
	}
	if _, err := buildDefaultOnly("x", []string{"S", "M"}, nil); err == nil {
		t.Error("two classes were accepted")
	}
}

func TestBootstrapSpansMonthYearRollover(t *testing.T) {
	tb := Table{"issue_events", ClassL, Monthly}
	sp := tb.Spans(time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC))
	want := []string{"issue_events_2026_12", "issue_events_2027_01", "issue_events_2027_02", "issue_events_2027_03"}
	if len(sp) != len(want) {
		t.Fatalf("spans = %v", sp)
	}
	for i, w := range want {
		if sp[i].Name != w {
			t.Errorf("span %d = %s, want %s", i, sp[i].Name, w)
		}
	}
	if d := (Table{"x", ClassS, Daily}).Spans(time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)); d[0].Name != "x_2026_12_31" || d[1].Name != "x_2027_01_01" {
		t.Errorf("daily rollover: %s %s", d[0].Name, d[1].Name)
	}
}

func TestDefaultRowsErrorIsCoded(t *testing.T) {
	tb, sp := Table{"issue_events", ClassL, Monthly}, Span{Name: "issue_events_2026_12"}
	pg := &pgconn.PgError{Code: "23514", Message: `updated partition constraint for default partition "issue_events_default" would be violated by some row`}
	if err := defaultRowsError(tb, sp, pg); !errors.Is(err, ErrDefaultHasRows) || !errors.Is(err, pg) {
		t.Fatalf("err = %v", err)
	}
	other := &pgconn.PgError{Code: "23514", Message: "new row violates check constraint"}
	if err := defaultRowsError(tb, sp, other); errors.Is(err, ErrDefaultHasRows) {
		t.Fatal("an unrelated check violation became partition_default_has_rows")
	}
}
