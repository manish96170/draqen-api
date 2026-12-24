package filter

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

type relCase struct {
	ID         string          `json:"id"`
	Now        string          `json:"now"`
	TZ         string          `json:"tz"`
	Value      string          `json:"value"`
	ColumnType string          `json:"column_type"`
	Expected   json.RawMessage `json:"expected"`
}

type relWant struct {
	Error    string `json:"error"`
	Instant  string `json:"instant"`
	Date     string `json:"date"`
	Day      bool   `json:"day"`
	DayStart string `json:"day_start"`
	DayEnd   string `json:"day_end"`
}

func utc(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestRelDateCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/reldate-cases.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	n := 0
	for sc.Scan() {
		var c relCase
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		n++
		t.Run(c.ID, func(t *testing.T) {
			loc, err := time.LoadLocation(c.TZ)
			if err != nil {
				t.Fatal(err)
			}
			var want relWant
			if err := json.Unmarshal(c.Expected, &want); err != nil {
				t.Fatal(err)
			}
			got, err := ResolveDate(c.Value, RelCtx{Now: utc(t, c.Now), TZ: loc})
			if want.Error != "" {
				if err == nil || err.Error()[:len(want.Error)] != want.Error {
					t.Fatalf("want error %s, got %v", want.Error, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !got.Instant.Equal(utc(t, want.Instant)) || got.Date != want.Date || got.Day != want.Day {
				t.Fatalf("got %v %s %v, want %+v", got.Instant, got.Date, got.Day, want)
			}
			if want.DayStart != "" && (!got.DayStart.Equal(utc(t, want.DayStart)) || !got.DayEnd.Equal(utc(t, want.DayEnd))) {
				t.Fatalf("day [%v, %v), want [%s, %s)", got.DayStart, got.DayEnd, want.DayStart, want.DayEnd)
			}
		})
	}
	if n < 30 {
		t.Fatalf("only %d cases", n)
	}
}

func TestResolveDateIsDeterministic(t *testing.T) {
	c := RelCtx{Now: time.Date(2026, 1, 31, 9, 0, 0, 0, time.UTC)}
	a, _ := ResolveDate("P1M", c)
	b, _ := ResolveDate("P1M", c)
	if a != b || !errors.Is(ErrBadDuration, ErrBadDuration) {
		t.Fatal("not deterministic")
	}
}
