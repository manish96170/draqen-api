package migrate

import (
	"context"
	"errors"
	"fmt"
)

// Down reverts the n most recently planned applied expand files that have a Down section (dev and staging only).
func (r *Runner) Down(ctx context.Context, n int) ([]Record, error) {
	if n < 1 || n > 50 {
		return nil, errors.New("migrate: down needs 1 to 50 steps")
	}
	rel, applied, err := r.prepare(ctx)
	if err != nil {
		return nil, err
	}
	defer rel()
	if _, err := BuildPlan(r.mods, r.files, applied, false); err != nil {
		return nil, err
	}
	have := map[Dep]Record{}
	for _, a := range applied {
		have[Dep{a.Module, a.Version}] = a
	}
	var out []Record
	for i := len(r.files) - 1; i >= 0 && len(out) < n; i-- {
		f := r.files[i]
		a, ok := have[Dep{f.Module, f.Version}]
		if !ok {
			continue
		}
		if f.Phase != Expand || len(f.Down) == 0 {
			return out, fmt.Errorf("%w: %s@%d", ErrNoDown, f.Module, f.Version)
		}
		if err := r.st.Revert(ctx, f); err != nil {
			return out, err
		}
		out = append(out, a)
	}
	return out, nil
}

// Repair deletes every dirty record (a `-- +notx` file that failed or crashed, in either direction) so the file is
// pending again. Before that it drops any INVALID index the file would build (a failed CREATE INDEX CONCURRENTLY leaves
// one behind, and IF NOT EXISTS would skip it), and a rerun verifies every index is valid before clearing dirty.
// After a failed Down the file is pending again, so Up rebuilds what the partial revert removed.
func (r *Runner) Repair(ctx context.Context) ([]Record, error) {
	rel, applied, err := r.prepare(ctx)
	if err != nil {
		return nil, err
	}
	defer rel()
	var out []Record
	for _, a := range applied {
		if !a.Dirty {
			continue
		}
		if err := r.dropInvalid(ctx, a); err != nil {
			return out, err
		}
		if err := r.st.Forget(ctx, a.Module, a.Version); err != nil {
			return out, err
		}
		out = append(out, a)
	}
	return out, nil
}

// StatusRow is one line of `dq migrate status`.
type StatusRow struct {
	Module  string
	Version int64
	Name    string
	Phase   Phase
	State   string // applied, pending, dirty, changed, missing
}

// Status lists every file and every applied record without taking the lock (it only makes sure the bookkeeping table exists).
func (r *Runner) Status(ctx context.Context) ([]StatusRow, error) {
	if err := r.st.Bootstrap(ctx); err != nil {
		return nil, err
	}
	applied, err := r.st.Applied(ctx)
	if err != nil {
		return nil, err
	}
	have := map[Dep]Record{}
	for _, a := range applied {
		have[Dep{a.Module, a.Version}] = a
	}
	var out []StatusRow
	for _, f := range r.files {
		row := StatusRow{f.Module, f.Version, f.Name, f.Phase, "pending"}
		if a, ok := have[Dep{f.Module, f.Version}]; ok {
			delete(have, Dep{f.Module, f.Version})
			row.State = "applied"
			if a.Dirty {
				row.State = "dirty"
			} else if a.Checksum != f.Checksum {
				row.State = "changed"
			}
		}
		out = append(out, row)
	}
	for _, a := range applied {
		if _, left := have[Dep{a.Module, a.Version}]; left {
			out = append(out, StatusRow{a.Module, a.Version, a.Name, a.Phase, "missing"})
		}
	}
	return out, nil
}

func (r *Runner) dropInvalid(ctx context.Context, a Record) error {
	for _, f := range r.files {
		if f.Module == a.Module && f.Version == a.Version && f.NoTx {
			return r.st.DropInvalidIndexes(ctx, createdIndexes(f.Up))
		}
	}
	return nil
}
