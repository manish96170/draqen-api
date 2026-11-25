package testkit

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
)

// Each clone holds rows tagged with its own index; reading back concurrently must return exactly that set and nothing from a sibling.
// Clones are created in the test goroutine (Skip/Fatal must not run in workers); the workers only query and report errors.
func TestParallelClonesHaveDistinctRowSets(t *testing.T) {
	const clones, rows = 6, 5
	ws := "00000000-0000-0000-0000-000000000001"
	want := make([][]string, clones)
	dbs := make([]*TestDB, clones)
	for i := range clones {
		var ins string
		for r := range rows {
			id := fmt.Sprintf("00000000-0000-0000-%04d-%012d", i, r)
			want[i] = append(want[i], id)
			ins += fmt.Sprintf(";INSERT INTO public.fx_tenant VALUES ('%s', '%s')", ws, id)
		}
		dbs[i] = NewDBWith(t, Options{OwnerSQL: fixtureForce + ";SET app.workspace_id = '" + ws + "'" + ins})
	}
	got := make([][]string, clones)
	errs := make([]error, clones)
	var wg sync.WaitGroup
	for i := range clones {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i], errs[i] = readIDs(dbs[i], ws)
		}()
	}
	wg.Wait()
	for i := range clones {
		if errs[i] != nil {
			t.Errorf("clone %d: %v", i, errs[i])
			continue
		}
		if !slices.Equal(got[i], want[i]) {
			t.Errorf("clone %d sees %v, want exactly %v", i, got[i], want[i])
		}
	}
}

func readIDs(d *TestDB, ws string) ([]string, error) {
	ctx := context.Background()
	cn, err := d.Pool().Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer cn.Release()
	if _, err := cn.Exec(ctx, `SET app.workspace_id = '`+ws+`'`); err != nil {
		return nil, err
	}
	rs, err := cn.Query(ctx, `SELECT id::text FROM public.fx_tenant ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var ids []string
	for rs.Next() {
		var s string
		if err := rs.Scan(&s); err != nil {
			return nil, err
		}
		ids = append(ids, s)
	}
	return ids, rs.Err()
}
