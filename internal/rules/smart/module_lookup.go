package smart

import "sync/atomic"

// MaxInflightLookups bounds the provider calls that are running at any moment, process wide, including calls the
// evaluator already gave up on. Go cannot stop a goroutine, so a provider that ignores its context is abandoned:
// the evaluator returns the budget error at the deadline and the call keeps its slot until the provider returns.
// A slot is reserved with a compare-and-swap before the call starts and released when the provider call returns,
// so running plus abandoned calls never exceed the cap; at the cap new lookups are refused with the budget error.
// The rules engine must therefore keep concurrent evaluations (each has at most one lookup in flight) below it.
const MaxInflightLookups = 32

var inflight atomic.Int64

func acquireLookup() bool {
	for {
		n := inflight.Load()
		if n >= MaxInflightLookups {
			return false
		}
		if inflight.CompareAndSwap(n, n+1) {
			return true
		}
	}
}

type lookupResult struct {
	v    Value
	ok   bool
	err  error  // the provider's own error: only its presence is used
	ours *Error // classified by the evaluator: budget refusal or a provider panic
}

// callProvider runs one lookup under the evaluation context and waits for it only until the context ends.
// A panic in the provider becomes an error.
func (s *state) callProvider(path []Seg) lookupResult {
	if !acquireLookup() {
		return lookupResult{ours: errAt(CodeBudget, 0, "too many lookups in flight")}
	}
	ch := make(chan lookupResult, 1)
	go func() {
		var r lookupResult
		defer func() {
			if recover() != nil {
				r = lookupResult{ours: errAt(CodeProvider, 0, "provider panicked")}
			}
			inflight.Add(-1)
			ch <- r
		}()
		r.v, r.ok, r.err = s.env.Provider.Lookup(s.ctx, path)
	}()
	select {
	case r := <-ch:
		return r
	case <-s.ctx.Done():
		return lookupResult{ours: errAt(CodeBudget, 0, "lookup did not return before the deadline")}
	}
}
