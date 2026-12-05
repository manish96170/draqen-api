package bootstrap

import (
	"errors"
	"fmt"
)

// Register runs every module's Register in order and reports every failure, each naming its module. A nil module, an empty or duplicate name
// and a panic (the router panics on a duplicate or unknown operation id) are failures too; the other modules still run so one pass shows all.
func Register(app *App, mods []Module) error {
	var errs []error
	names := map[string]bool{}
	for i, m := range mods {
		name, err := nameOf(m)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("module #%d: %w", i, err))
		case names[name]:
			errs = append(errs, fmt.Errorf("module %q: registered twice", name))
		default:
			names[name] = true
			if err := safeRegister(m, app); err != nil {
				errs = append(errs, fmt.Errorf("module %q: %w", name, err))
			}
		}
	}
	return errors.Join(errs...)
}

func nameOf(m Module) (name string, err error) {
	if m == nil {
		return "", errors.New("is nil")
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("Name panicked: %v", r)
		}
	}()
	if name = m.Name(); name == "" {
		return "", errors.New("has an empty name")
	}
	return name, nil
}

func safeRegister(m Module, app *App) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("Register panicked: %v", r)
		}
	}()
	return m.Register(app)
}
