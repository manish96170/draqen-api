package issues_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/manish96170/draqen-api/internal/issues"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestMockGatesPreservesChangedPresence(t *testing.T) {
	cases := []struct {
		name    string
		create  bool
		changed []string
	}{
		{name: "create", create: true},
		{name: "unknown update"},
		{name: "empty update", changed: []string{}},
		{name: "explicit keys", changed: []string{"status_id", "add_label_ids", "custom.00000000-0000-4000-8000-0000000000aa", "custom:environment"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			g := &issues.MockGates{CheckFn: func(_ context.Context, _ db.Querier, in issues.ChangeInput) (*issues.ChangeDecision, error) {
				called = true
				if in.Create != tc.create || !reflect.DeepEqual(in.Changed, tc.changed) {
					t.Errorf("got create=%t changed=%#v, want create=%t changed=%#v", in.Create, in.Changed, tc.create, tc.changed)
				}
				return &issues.ChangeDecision{Allowed: true}, nil
			}}
			_, err := g.CheckChange(context.Background(), nil, issues.ChangeInput{Create: tc.create, Changed: tc.changed})
			if err != nil || !called {
				t.Fatalf("CheckChange: called=%t err=%v", called, err)
			}
		})
	}
}
