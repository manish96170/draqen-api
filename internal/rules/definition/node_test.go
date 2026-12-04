package definition

import (
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/rules"
)

func asError(err error, target **Error) bool { return errors.As(err, target) }

func TestWalkOrderPathsAndDepth(t *testing.T) {
	d, err := Decode(fixtures(t)["notify_on_high_priority.json"])
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	err = Walk(d.Steps, func(v Visit) error {
		got = append(got, v.Path+":"+string(v.Node.Kind)+":"+string(rune('0'+v.Depth)))
		return nil
	})
	want := []string{"steps[0]:if:1", "steps[0].then[0]:action:2", "steps[0].else[0]:action:2"}
	if err != nil || len(got) != len(want) {
		t.Fatalf("got %v err %v", got, err)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("visit %d: got %s want %s", i, got[i], want[i])
		}
	}
}

func TestWalkStopsOnError(t *testing.T) {
	steps := []rules.Node{{ID: "a", Kind: rules.KindDelay}, {ID: "b", Kind: rules.KindDelay}}
	stop := errors.New("stop")
	n := 0
	if err := Walk(steps, func(Visit) error { n++; return stop }); !errors.Is(err, stop) || n != 1 {
		t.Fatalf("walk must stop at the first error: %v after %d", err, n)
	}
}

func TestWalkRefusesBeyondMaxDepth(t *testing.T) {
	var n rules.Node
	n = rules.Node{ID: "x", Kind: rules.KindDelay}
	for i := 0; i < MaxDepth+5; i++ {
		n = rules.Node{ID: "i", Kind: rules.KindIf, Then: []rules.Node{n}}
	}
	visited := 0
	err := Walk([]rules.Node{n}, func(Visit) error { visited++; return nil })
	wantCode(t, err, CodeDepth)
	if visited > MaxDepth+1 {
		t.Fatalf("walk went %d levels before refusing", visited)
	}
}
