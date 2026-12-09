package translation

import (
	"context"
	"fmt"
	"sync"

	"github.com/manish96170/draqen-api/internal/translation/glossary"
	"github.com/manish96170/draqen-api/internal/translation/segment"
)

// identity is the translator of the tester's skip_provider mode: protect and restore only, no cost.
type identity struct{}

func (identity) Translate(_ context.Context, text string, _ glossary.Request) (string, error) {
	return text, nil
}

// translate runs steps 4 to 9 of F24 8.2 for the prepared job.
func (j *job) translate(ctx context.Context) (Result, error) {
	ex, err := j.modes()
	if err != nil {
		return Result{}, err
	}
	segs := make([]seg, len(ex.Blocks))
	for i, b := range ex.Blocks {
		if !b.Translatable {
			segs[i] = seg{text: b.Source, done: true, skip: true}
		}
	}
	j.lookup(ctx, ex, segs)
	leaders, groups := j.group(ex, segs)
	st := newState(j, estimate(ex, leaders))
	j.runLeaders(ctx, st, leaders, segs)
	for _, i := range leaders {
		for _, f := range groups[i] {
			segs[f] = segs[i]
			segs[f].entry = nil
		}
	}
	if err := st.settle(ctx); err != nil {
		j.s.degraded.Add(1)
	}
	j.putEntries(ctx, segs)
	j.recordHits(ctx, segs)
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := j.failure(st, segs); err != nil {
		return Result{}, err
	}
	return j.assemble(ex, segs, st)
}

// modes extracts the doc once for every markup mode a provider needs and checks that the block lists agree.
func (j *job) modes() (*segment.Extraction, error) {
	ex, err := j.extraction(j.mode)
	if err != nil {
		return nil, err
	}
	for _, r := range j.refs {
		o, err := j.extraction(modeOf(r))
		if err != nil {
			return nil, err
		}
		if len(o.Blocks) != len(ex.Blocks) {
			return nil, fmt.Errorf("%w: block lists differ between markup modes", ErrBadInput)
		}
	}
	return ex, nil
}

// group merges blocks with the same source text (F24 8.2 step 5): the first is the leader, the rest copy its result.
func (j *job) group(ex *segment.Extraction, segs []seg) ([]int, map[int][]int) {
	lead := map[string]int{}
	groups := map[int][]int{}
	var leaders []int
	for i, b := range ex.Blocks {
		if segs[i].done {
			continue
		}
		if l, ok := lead[b.Source]; ok {
			groups[l] = append(groups[l], i)
			continue
		}
		lead[b.Source] = i
		leaders = append(leaders, i)
	}
	return leaders, groups
}

func estimate(ex *segment.Extraction, leaders []int) int64 {
	var n int64
	for _, i := range leaders {
		n += int64(len([]rune(ex.Blocks[i].Source)))
	}
	return n
}

// runLeaders translates the leaders with at most MaxConcurrency calls in flight. Each worker writes its own slots only.
func (j *job) runLeaders(ctx context.Context, st *state, leaders []int, segs []seg) {
	n := j.set.MaxConcurrency
	if n <= 0 {
		n = DefaultConcurrency
	}
	n = min(n, len(leaders))
	idx := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < n; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range idx {
				segs[i] = j.safeOne(ctx, st, i)
			}
		}()
	}
dispatch:
	for _, i := range leaders {
		select {
		case idx <- i:
		case <-ctx.Done():
			break dispatch
		}
	}
	close(idx)
	wg.Wait()
}
