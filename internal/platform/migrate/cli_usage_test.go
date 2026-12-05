package migrate

import (
	"context"
	"errors"
	"testing"
)

// A bad flag, no subcommand and an unknown subcommand are usage errors, and none of them opens a connection.
func TestCLIUsageErrorsOpenNothing(t *testing.T) {
	opened := false
	c := CLI{Getenv: func(string) string { return "postgres://x" },
		Open: func(context.Context, string) (store, func(), error) {
			opened = true
			return nil, func() {}, errors.New("no")
		}}
	for _, args := range [][]string{nil, {"bogus"}, {"up", "-nope"}, {"status", "-n", "x"}, {"down", "-yes", "0"}, {"up", "x"}, {"repair", "x"}, {"new", "m"}, {"new", "a", "b", "c"}} {
		if err := c.Run(context.Background(), args); !errors.Is(err, ErrUsage) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if opened {
		t.Fatal("a usage error opened a connection")
	}
}
