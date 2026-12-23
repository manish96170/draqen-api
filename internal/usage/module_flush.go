package usage

import (
	"bytes"
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
)

// Flush writes the buffered cells as one batch and evaluates thresholds. Concurrent calls queue behind each other. A failed flush keeps
// every cell (restored in the buffer) for the next attempt, so nothing is lost silently and nothing is counted twice.
func (e *Engine) Flush(ctx context.Context) error {
	e.flushMu.Lock()
	defer e.flushMu.Unlock()
	cells := e.buf.drain()
	if len(cells) == 0 {
		e.th.retry(ctx)
		return nil
	}
	rows, rules, limits, err := e.prepare(ctx, cells)
	if err != nil {
		e.own.Lock()
		e.buf.restore(cells)
		e.stage("restored")
		e.buf.settle()
		e.stage("left")
		e.own.Unlock()
		e.count(ctx, "usage_flush_failed", 1)
		return err
	}
	e.own.Lock()
	if _, err := e.d.Store.Apply(ctx, rows); err != nil {
		e.buf.restore(cells)
		e.stage("restored")
		e.buf.settle()
		e.stage("left")
		e.own.Unlock()
		e.count(ctx, "usage_flush_failed", 1)
		return err
	}
	e.reads.clear()
	e.stage("cleared")
	e.buf.settle()
	e.stage("left")
	e.own.Unlock()
	e.count(ctx, "usage_flush_rows", float64(len(rows)))
	e.afterApply(ctx, rows, rules, limits)
	e.th.retry(ctx)
	return nil
}

// prepare builds the rows sorted by primary key (a stable lock order for the store) with the limit snapshot of each row. An unreadable
// limit fails the flush: counters are never committed with no way to evaluate their thresholds.
func (e *Engine) prepare(ctx context.Context, cells []cell) ([]Row, map[string]Rule, map[tkey]int64, error) {
	rows := make([]Row, 0, len(cells))
	rules := map[string]Rule{}
	limits := map[tkey]int64{}
	for _, c := range cells {
		row := Row{Workspace: c.k.ws, Metric: c.k.metric, Period: c.k.periodStart(), Dimension: c.k.dim, Value: c.v}
		if r, ok := e.ruleFor(c.k.metric); ok && c.k.dim == "" {
			rules[c.k.metric] = r
			tk := tkey{c.k.ws, r.Resource, row.Period, ""}
			lim, seen := limits[tk]
			if !seen {
				l, ok, err := e.limitFor(ctx, c.k.ws, r)
				if err != nil {
					return nil, nil, nil, err
				}
				if ok {
					lim = l
				}
				limits[tk] = lim
			}
			if lim > 0 {
				row.Limit = &lim
			}
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b Row) int {
		return cmp.Or(bytes.Compare(a.Workspace[:], b.Workspace[:]), strings.Compare(a.Metric, b.Metric), a.Period.Compare(b.Period), strings.Compare(a.Dimension, b.Dimension))
	})
	return rows, rules, limits, nil
}

func (e *Engine) afterApply(ctx context.Context, rows []Row, rules map[string]Rule, limits map[tkey]int64) {
	done := map[tkey]bool{}
	for _, row := range rows {
		r, ok := rules[row.Metric]
		tk := tkey{row.Workspace, r.Resource, row.Period, ""}
		if !ok || row.Dimension != "" || done[tk] || limits[tk] <= 0 {
			continue
		}
		done[tk] = true
		used, err := e.used(ctx, row.Workspace, row.Period, r)
		if err != nil {
			e.count(ctx, "usage_threshold_read_failed", 1)
			continue
		}
		e.th.evaluate(ctx, row.Workspace, row.Period, r, used, limits[tk])
	}
}

// Start runs the size and time triggers in one goroutine; Close stops it and flushes. Start is idempotent.
func (e *Engine) Start() {
	e.once.Do(func() {
		t := time.NewTicker(e.cfg.FlushEvery)
		e.wg.Add(1)
		go func() {
			defer e.wg.Done()
			defer t.Stop()
			for {
				select {
				case <-t.C:
				case <-e.kick:
				case <-e.stop:
					return
				}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				_ = e.Flush(ctx)
				cancel()
			}
		}()
	})
}

// Close stops the loop, waits for it and flushes what is left with ctx (shutdown flush).
func (e *Engine) Close(ctx context.Context) error {
	e.closed.Store(true)
	e.stopOnce.Do(func() { close(e.stop) })
	e.wg.Wait()
	return e.Flush(ctx)
}

func (e *Engine) stage(s string) {
	if e.hook != nil {
		e.hook(s)
	}
}
