package gates_test

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

type spyReqs struct{ got **gates.Change }

func (s spyReqs) Missing(_ context.Context, _ db.Querier, ch *gates.Change) ([]gates.Missing, error) {
	*s.got = ch
	return nil, nil
}

// Change.Before reaches the requirement port untouched; nil (create or unknown) stays nil.
func TestChangeBeforeReachesRequirements(t *testing.T) {
	for name, before := range map[string]any{"update": map[string]string{"a": "x"}, "create or unknown": nil} {
		t.Run(name, func(t *testing.T) {
			var seen *gates.Change
			s := evaluator(fakeLoader{}, fakePolicy{}, gates.Deps{}).WithRequirements(spyReqs{&seen})
			ch := change()
			ch.Before = before
			if _, err := s.Plan(bg, nil, ch); err != nil {
				t.Fatal(err)
			}
			if seen == nil || (before == nil) != (seen.Before == nil) {
				t.Fatalf("seen %+v", seen)
			}
		})
	}
}
