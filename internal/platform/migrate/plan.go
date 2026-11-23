package migrate

import (
	"fmt"
)

// BuildPlan returns the pending files in run order: every expand file first, then (when contract is true) every
// contract file, each phase in module topological order, then version. files must already be in
// that order (Load does it). Applied records are verified first (checksum, name, phase, missing file) and a dirty
// record blocks everything. Pending contract files are returned only when contract is true. A version older than
// the newest applied one is allowed when it is not applied and each of its dependencies is applied or planned earlier.
func BuildPlan(mods []Module, files []File, applied []Record, contract bool) ([]File, error) {
	byKey := make(map[Dep]File, len(files))
	for _, f := range files {
		byKey[Dep{f.Module, f.Version}] = f
	}
	for _, r := range applied {
		if r.Dirty {
			return nil, fmt.Errorf("%w: %s@%d %s", ErrDirty, r.Module, r.Version, r.Name)
		}
	}
	if err := verifyApplied(byKey, applied); err != nil {
		return nil, err
	}
	done := make(map[Dep]bool, len(applied))
	for _, r := range applied {
		done[Dep{r.Module, r.Version}] = true
	}
	var plan []File
	phases := []Phase{Expand}
	if contract {
		phases = append(phases, Contract)
	}
	for _, ph := range phases {
		if err := planPhase(mods, files, byKey, done, ph, &plan); err != nil {
			return nil, err
		}
	}
	return plan, nil
}

// planPhase appends the pending files of one phase: all expands are planned before any contract (F00 8.6).
func planPhase(mods []Module, files []File, byKey map[Dep]File, done map[Dep]bool, ph Phase, plan *[]File) error {
	for _, f := range files {
		if done[Dep{f.Module, f.Version}] || f.Phase != ph {
			continue
		}
		allowed := Closure(mods, f.Module)
		for _, d := range f.Depends {
			if _, ok := byKey[d]; !ok {
				return fmt.Errorf("migrate: %s@%d depends on %s@%d, which has no file", f.Module, f.Version, d.Module, d.Version)
			}
			if d.Module != f.Module && !allowed[d.Module] {
				return fmt.Errorf("migrate: %s@%d depends on module %s, which is not among its module dependencies", f.Module, f.Version, d.Module)
			}
			if !done[d] {
				return fmt.Errorf("migrate: %s@%d depends on %s@%d, which is not applied or planned earlier", f.Module, f.Version, d.Module, d.Version)
			}
		}
		done[Dep{f.Module, f.Version}] = true
		*plan = append(*plan, f)
	}
	return nil
}
