package smart

import "sync/atomic"

// MaxAbandonedLookups bounds the provider calls that did not return by the deadline and are still running.
// Go cannot stop a goroutine, so a provider that ignores its context is abandoned: the evaluator returns the budget
// error at the deadline, the call keeps running until the provider returns, and its result is dropped. While this
// many are outstanding, new lookups are refused (budget error) instead of starting more goroutines.
const MaxAbandonedLookups = 32

var abandoned atomic.Int64

type lookupResult struct {
	v    Value
	ok   bool
	err  error  // the provider's own error: only its presence is used
	ours *Error // classified by the evaluator: budget refusal or a provider panic
}

// callProvider runs one lookup under the evaluation context and waits for it only until the context ends.
// A panic in the provider becomes an error.
func (s *state) callProvider(path []Seg) lookupResult {
	if abandoned.Load() >= MaxAbandonedLookups {
		return lookupResult{ours: errAt(CodeBudget, 0, "too many unresponsive lookups")}
	}
	ch := make(chan lookupResult, 1)
	go func() {
		var r lookupResult
		defer func() {
			if recover() != nil {
				r = lookupResult{ours: errAt(CodeProvider, 0, "provider panicked")}
			}
			ch <- r
		}()
		r.v, r.ok, r.err = s.env.Provider.Lookup(s.ctx, path)
	}()
	select {
	case r := <-ch:
		return r
	case <-s.ctx.Done():
		abandoned.Add(1)
		go func() {
			<-ch
			abandoned.Add(-1)
		}()
		return lookupResult{ours: errAt(CodeBudget, 0, "lookup did not return before the deadline")}
	}
}
