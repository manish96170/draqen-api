package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// ssmBatch is the GetParameters limit of SSM Parameter Store.
const ssmBatch = 10

// SSMAPI is the port over SSM GetParameters (WithDecryption). It returns the value of every name it found; a missing name is simply absent.
// The AWS adapter lives with the binaries (F00-U24); tests pass a fake. Implementations must not put a value into an error.
type SSMAPI interface {
	GetParameters(ctx context.Context, names []string) (map[string]string, error)
}

// Secrets reads SSM parameters in batches and keeps every value it has read for the life of the process (one cold start): a name is fetched
// once, however many times it is asked for. A call is all or nothing: when any batch fails, nothing it read is cached.
type Secrets struct {
	api   SSMAPI
	mu    sync.Mutex
	vals  map[string]string
	calls int
}

func NewSecrets(api SSMAPI) *Secrets { return &Secrets{api: api, vals: map[string]string{}} }

// Calls is the number of GetParameters calls made so far.
func (s *Secrets) Calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// Get returns the values of names, fetching only the uncached ones in batches of ten.
func (s *Secrets) Get(ctx context.Context, names ...string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var todo []string
	seen := map[string]bool{}
	for _, n := range names {
		if _, ok := s.vals[n]; !ok && !seen[n] {
			todo = append(todo, n)
		}
		seen[n] = true
	}
	sort.Strings(todo)
	if len(todo) > 0 && s.api == nil {
		return nil, errors.New("bootstrap: an SSM reference is set but no SSM client was supplied")
	}
	fetched := map[string]string{}
	for len(todo) > 0 {
		n := min(ssmBatch, len(todo))
		s.calls++
		got, err := s.api.GetParameters(ctx, todo[:n])
		if err != nil {
			return nil, fmt.Errorf("bootstrap: ssm GetParameters: %w", err)
		}
		for _, name := range todo[:n] {
			v, ok := got[name]
			if !ok || v == "" {
				return nil, fmt.Errorf("bootstrap: ssm parameter %q not found or empty", name)
			}
			fetched[name] = v
		}
		todo = todo[n:]
	}
	for k, v := range fetched { // all or nothing: a failed call leaves the cache as it was
		s.vals[k] = v
	}
	out := make(map[string]string, len(names))
	for _, n := range names {
		out[n] = s.vals[n]
	}
	return out, nil
}

// ResolveDSNs fills the DSNs given as SSM references into st.DB with one batched read (cached by sec).
func ResolveDSNs(ctx context.Context, st *Settings, sec *Secrets) error {
	var names []string
	for _, v := range dsnVars {
		if ref := st.Refs[v.env]; ref != "" {
			names = append(names, ref)
		}
	}
	if len(names) == 0 {
		return nil
	}
	got, err := sec.Get(ctx, names...)
	if err != nil {
		return err
	}
	for _, v := range dsnVars {
		if ref := st.Refs[v.env]; ref != "" {
			v.set(&st.DB, got[ref])
		}
	}
	return nil
}
