package adapters

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestMalformedPayloads(t *testing.T) {
	long := `"` + strings.Repeat(`x","`, MaxTicksPerEvent) + `x"`
	for name, raw := range map[string]string{
		"empty":        `{}`,
		"no due":       `{"tick":"t"}`,
		"bad due":      `{"tick":"t","due":"yesterday"}`,
		"no tick":      `{"due":"` + due + `"}`,
		"empty list":   `{"ticks":[],"due":"` + due + `"}`,
		"both":         `{"tick":"a","ticks":["b"],"due":"` + due + `"}`,
		"duplicate":    `{"ticks":["a","a"],"due":"` + due + `"}`,
		"empty name":   `{"ticks":["a",""],"due":"` + due + `"}`,
		"bad name":     `{"ticks":["A b"],"due":"` + due + `"}`,
		"job kind":     `{"ticks":["tick-1m","system.daily"],"due":"` + due + `"}`,
		"job kind _":   `{"ticks":["usage.rollover"],"due":"` + due + `"}`,
		"underscore":   `{"ticks":["a_b"],"due":"` + due + `"}`,
		"oversized":    `{"ticks":[` + long + `],"due":"` + due + `"}`,
		"list bad due": `{"ticks":["a"],"due":"soon"}`,
		"list no due":  `{"ticks":["a"]}`,
		"label only":   `{"schedule":"tick-1m","due":"` + due + `"}`,
	} {
		f := newFake("a", "t")
		_, err := TickHandler(f)(context.Background(), event(t, raw))
		if !errors.Is(err, ErrBadTickEvent) || len(f.ran) != 0 {
			t.Fatalf("%s: %v ran %v", name, err, f.ran)
		}
	}
}

func TestParseTickRefusesAList(t *testing.T) {
	if _, _, err := ParseTick(TickEvent{Tick: "a", Ticks: []string{"b"}, Due: "2026-12-05T10:00:00Z"}); err == nil {
		t.Fatal("accepted")
	}
	if _, _, err := ParseTick(TickEvent{Ticks: []string{"b"}, Due: "2026-12-05T10:00:00Z"}); err == nil {
		t.Fatal("a single-tick consumer accepted a list")
	}
}
