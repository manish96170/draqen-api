package events

import (
	"context"
	"errors"
	"sort"
	"time"
)

// The catchStore of the world: the real lease rules (catchState methods) under one mutex, the row lock of Postgres.
func (w *world) get(k catchKey) *catchState {
	if w.states[k] == nil {
		s := bootState()
		w.states[k] = &s
	}
	return w.states[k]
}

func (w *world) peek(_ context.Context, k catchKey) (catchState, bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if s := w.states[k]; s != nil {
		return *s, true, nil
	}
	return catchState{}, false, nil
}
func (w *world) start(_ context.Context, k catchKey) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.get(k)
	return nil
}
func (w *world) lease(_ context.Context, k catchKey, token string, now time.Time, gated bool) (catchState, leaseResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.get(k)
	next, res := s.acquire(now, token, gated)
	if res == leaseOK && gated && now.UnixMicro() < s.NextAt {
		w.t.Errorf("a pass started at %v inside the back-off that runs to %v", now, time.UnixMicro(s.NextAt))
	}
	if res != leaseBackoff {
		*s = next
	}
	if res == leaseOK {
		if w.holders++; w.holders > w.maxHold {
			w.maxHold = w.holders
		}
	}
	return next, res, nil
}
func (w *world) save(_ context.Context, k catchKey, token string, now time.Time, st catchState) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	next, ok := w.get(k).progress(token, now, st)
	*w.get(k) = next
	return ok, nil
}
func (w *world) finish(_ context.Context, k catchKey, token string, now time.Time, reruns int, end func(catchState, bool) catchState) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	next, again, ok := w.get(k).finish(token, now, reruns, end)
	if !ok {
		return false, errLeaseLost
	}
	if *w.get(k) = next; !again {
		w.holders--
	}
	return again, nil
}
func (w *world) page(_ context.Context, k catchKey, from Position, limit int) ([]outbound, error) {
	w.mu.Lock()
	w.froms = append(w.froms, from)
	call := len(w.froms)
	w.mu.Unlock()
	if w.onPage != nil {
		if err := w.onPage(from, call); err != nil {
			return nil, err
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []outbound
	for _, r := range w.rows {
		if r.other || !from.Less(pos(r.n)) {
			continue
		}
		out = append(out, outbound{id: r.id, created: r.created, typ: "t", pos: pos(r.n), relayed: r.relayed})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].pos.Less(out[j].pos) })
	out = out[:min(limit, len(out))]
	if w.onRead != nil {
		w.mu.Unlock()
		w.onRead(call)
		w.mu.Lock()
	}
	return out, nil
}

func (w *world) recheck(_ context.Context, _ catchKey, ps []Position) (out []outbound, _ error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.recheckErr != nil {
		return nil, w.recheckErr
	}
	for _, r := range w.rows {
		for _, p := range ps {
			if !r.other && pos(r.n) == p {
				out = append(out, outbound{id: r.id, created: r.created, typ: "t", pos: p, relayed: r.relayed})
			}
		}
	}
	return out, nil
}

func (w *world) due(_ context.Context, now time.Time, limit int) (out []catchKey, _ error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for k, s := range w.states {
		if s.Due && now.UnixMicro() >= s.NextAt && (s.Token == "" || now.UnixMicro() >= s.Until) {
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := w.states[out[i]], w.states[out[j]]
		return a.Last < b.Last || a.Last == b.Last && out[i].queue < out[j].queue
	})
	return out[:min(limit, len(out))], nil
}

var errBoom = errors.New("boom")
