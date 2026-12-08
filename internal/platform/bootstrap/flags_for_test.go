package bootstrap

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/flags"
)

func TestFlagsForIsGivenTheAppDatabaseAndSatisfiesTheFlagsPort(t *testing.T) {
	o := fullOptions(apiEnv())
	o.FlagsSource = nil
	var got db.DB
	o.FlagsFor = func(d db.DB) (flags.Source, error) { got = d; return fakeFlags{}, nil }
	a, err := BuildWith(context.Background(), o, db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(context.Background()) })
	if got == nil || got != a.DB {
		t.Fatalf("FlagsFor must receive the App's own database handle: %v", got)
	}
	if a.Flags == nil {
		t.Fatal("the flags engine is not built")
	}
}

func TestFlagsForFailureStopsTheBuildAndASetSourceWins(t *testing.T) {
	boom := errors.New("boom")
	o := fullOptions(apiEnv())
	o.FlagsSource = nil
	o.FlagsFor = func(db.DB) (flags.Source, error) { return nil, boom }
	if _, err := BuildWith(context.Background(), o, db.ProfileAPI); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	o = fullOptions(apiEnv())
	o.FlagsFor = func(db.DB) (flags.Source, error) { t.Fatal("an injected FlagsSource must win"); return nil, nil }
	a, err := BuildWith(context.Background(), o, db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	_ = a.Close(context.Background())
}
