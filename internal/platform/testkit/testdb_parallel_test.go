package testkit

import (
	"context"
	"fmt"
	"sync"
	"testing"
)

// Each clone writes rows tagged with its own index; reading back must return exactly that set and nothing from a sibling clone.
func TestParallelClonesHaveDistinctRowSets(t *testing.T) {
	const clones, rows = 6, 5
	ws := "00000000-0000-0000-0000-000000000001"
	got := make([][]string, clones)
	var wg sync.WaitGroup
	for i := range clones {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var ins string
			for r := range rows {
				ins += fmt.Sprintf(";INSERT INTO public.fx_tenant VALUES ('%s', '00000000-0000-0000-%04d-%012d')", ws, i, r)
			}
			d := NewDBWith(t, Options{OwnerSQL: fixtureForce + ";SET app.workspace_id = '" + ws + "'" + ins})
			cn, err := d.Pool().Acquire(context.Background())
			if err != nil {
				t.Error(err)
				return
			}
			defer cn.Release()
			if _, err := cn.Exec(context.Background(), `SET app.workspace_id = '`+ws+`'`); err != nil {
				t.Error(err)
				return
			}
			rs, err := cn.Query(context.Background(), `SELECT id::text FROM public.fx_tenant ORDER BY id`)
			if err != nil {
				t.Error(err)
				return
			}
			defer rs.Close()
			for rs.Next() {
				var s string
				if err := rs.Scan(&s); err != nil {
					t.Error(err)
					return
				}
				got[i] = append(got[i], s)
			}
		}()
	}
	wg.Wait()
	seen := map[string]int{}
	for i, ids := range got {
		if len(ids) != rows {
			t.Errorf("clone %d sees %d rows, want %d: %v", i, len(ids), rows, ids)
		}
		for _, id := range ids {
			if prev, dup := seen[id]; dup {
				t.Errorf("row %s visible in clones %d and %d", id, prev, i)
			}
			seen[id] = i
		}
	}
	if len(seen) != clones*rows {
		t.Errorf("distinct rows %d, want %d", len(seen), clones*rows)
	}
}
