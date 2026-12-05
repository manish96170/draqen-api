package boot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

type phraseModule struct {
	name string
	fn   func() error
}

func (m phraseModule) Name() string { return m.name }
func (m phraseModule) Register(*bootstrap.App) error {
	return m.fn()
}

// The phrase of the real port-list error in a module failure or panic, with a secret next to it, must not be treated as the safe list.
func TestPhraseOfTheMissingPortsErrorInAModuleDoesNotLeak(t *testing.T) {
	phrase := "bootstrap: missing ports for profile api: Snapshots " + sentinel
	for name, fn := range map[string]func() error{
		"error":   func() error { return errors.New(phrase) },
		"wrapped": func() error { return fmt.Errorf("wrap: %w", errors.New(phrase)) },
		"panic":   func() error { panic(phrase) },
	} {
		in := Inputs{Lookup: bootest.Env("DB_APP_DSN", bootest.DSN, "QUEUE_MODE", "postgres"), Options: bootest.Ports(),
			Modules: []bootstrap.Module{phraseModule{"m", fn}}}
		p, err := NewPlan(in, db.ProfileAPI)
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.Build(context.Background())
		f := Describe(err)
		if err == nil || f.Class == "missing-ports" || strings.Contains(f.Detail, sentinel) || strings.Contains(f.Detail, "missing ports") {
			t.Errorf("%s: class %q detail %q", name, f.Class, f.Detail)
		}
	}
}

func TestOnlyTheTypedMissingPortsErrorKeepsItsList(t *testing.T) {
	p, _ := NewPlan(Inputs{Lookup: bootest.Env("DB_APP_DSN", bootest.DSN, "QUEUE_MODE", "postgres")}, db.ProfileAPI)
	_, err := p.Build(context.Background())
	var mp *bootstrap.MissingPortsError
	f := Describe(err)
	if !errors.As(err, &mp) || f.Class != "missing-ports" || !strings.Contains(f.Detail, "FlagsSource") || !strings.Contains(f.Detail, "open items") {
		t.Fatalf("%v %+v", err, f)
	}
}
