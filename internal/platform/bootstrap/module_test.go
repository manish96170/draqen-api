package bootstrap

import (
	"errors"
	"strings"
	"testing"
)

type fakeMod struct {
	name string
	err  error
	boom bool
	ran  *[]string
}

func (m fakeMod) Name() string { return m.name }
func (m fakeMod) Register(*App) error {
	*m.ran = append(*m.ran, m.name)
	if m.boom {
		panic("duplicate operation id")
	}
	return m.err
}

func TestRegisterNamesEveryFailingModule(t *testing.T) {
	var ran []string
	cause := errors.New("no settings")
	err := Register(&App{}, []Module{
		fakeMod{name: "issues", ran: &ran}, fakeMod{name: "billing", err: cause, ran: &ran}, fakeMod{name: "search", boom: true, ran: &ran},
		fakeMod{name: "issues", ran: &ran}, fakeMod{name: "", ran: &ran}, nil, fakeMod{name: "views", ran: &ran},
	})
	if err == nil || !errors.Is(err, cause) {
		t.Fatalf("err = %v", err)
	}
	for _, w := range []string{`module "billing": no settings`, `module "search": Register panicked: duplicate operation id`,
		`module "issues": registered twice`, "module #4: has an empty name", "module #5: is nil"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error lacks %q:\n%v", w, err)
		}
	}
	if strings.Join(ran, ",") != "issues,billing,search,views" {
		t.Errorf("ran = %v: the other modules must still run", ran)
	}
}

func TestRegisterNoModules(t *testing.T) {
	if err := Register(&App{}, nil); err != nil {
		t.Fatal(err)
	}
}
