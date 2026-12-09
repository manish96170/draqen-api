package platform

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
)

type fakeMod struct{ name string }

func (f fakeMod) Name() string                { return f.name }
func (fakeMod) Register(*bootstrap.App) error { return nil }

func TestModulesIsTheSameListAsBefore(t *testing.T) {
	got := Modules()
	if len(got) != 1 || got[0].Name() != "rules" {
		t.Fatalf("Modules() = %v, want exactly the rules module", got)
	}
}

func TestModulesAreSortedByName(t *testing.T) {
	saved := registered
	t.Cleanup(func() { registered = saved })
	registered = map[string]bootstrap.Module{}
	for _, n := range []string{"zeta", "alpha", "mid"} {
		register(fakeMod{n})
	}
	var names []string
	for _, m := range Modules() {
		names = append(names, m.Name())
	}
	if len(names) != 3 || names[0] != "alpha" || names[1] != "mid" || names[2] != "zeta" {
		t.Fatalf("order %v", names)
	}
}

func TestRegisterPanicsOnDuplicate(t *testing.T) {
	saved := registered
	t.Cleanup(func() { registered = saved })
	registered = map[string]bootstrap.Module{}
	register(fakeMod{"a"})
	defer func() {
		if recover() == nil {
			t.Fatal("duplicate registration did not panic")
		}
	}()
	register(fakeMod{"a"})
}
