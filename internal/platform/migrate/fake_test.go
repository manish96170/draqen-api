package migrate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing/fstest"
	"time"
)

// fakeStore is an in-memory database shared by every runner that uses it.
type fakeStore struct {
	mu      sync.Mutex
	lk      chan struct{}
	applied []Record
	rels    map[string]string
	calls   []string
	failOn  int64
	hold    chan struct{} // when set, Apply blocks until it is closed
}

func newFake() *fakeStore { return &fakeStore{lk: make(chan struct{}, 1), rels: map[string]string{}} }

func (s *fakeStore) log(f string, a ...any) {
	s.mu.Lock()
	s.calls = append(s.calls, fmt.Sprintf(f, a...))
	s.mu.Unlock()
}

func (s *fakeStore) Lock(ctx context.Context, wait time.Duration) (func(), error) {
	select {
	case s.lk <- struct{}{}:
		return func() { <-s.lk }, nil
	case <-time.After(wait):
		return nil, ErrLockTimeout
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func (s *fakeStore) Bootstrap(context.Context) error { return nil }
func (s *fakeStore) Applied(context.Context) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Record(nil), s.applied...), nil
}
func (s *fakeStore) MinCompatible(_ context.Context, rel string) (string, error) {
	if v, ok := s.rels[rel]; ok {
		return v, nil
	}
	return "", ErrUnknownRelease
}
func (s *fakeStore) Apply(_ context.Context, f File, rel string) (Record, error) {
	if s.hold != nil {
		<-s.hold
	}
	s.log("apply %s@%d", f.Module, f.Version)
	r := record(f, rel, 1, false)
	s.mu.Lock()
	defer s.mu.Unlock()
	if f.Version == s.failOn {
		if f.NoTx {
			r.Dirty = true
			s.applied = append(s.applied, r)
		}
		return Record{}, &StepError{Module: f.Module, Version: f.Version, Name: f.Name, Code: "42601"}
	}
	s.applied = append(s.applied, r)
	return r, nil
}
func (s *fakeStore) Revert(_ context.Context, f File) error {
	s.log("revert %s@%d", f.Module, f.Version)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, a := range s.applied {
		if a.Module == f.Module && a.Version == f.Version {
			s.applied = append(s.applied[:i], s.applied[i+1:]...)
		}
	}
	return nil
}
func (s *fakeStore) Forget(_ context.Context, m string, v int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, a := range s.applied {
		if a.Module == m && a.Version == v && a.Dirty {
			s.applied = append(s.applied[:i], s.applied[i+1:]...)
			return nil
		}
	}
	return errors.New("not dirty")
}

const testModules = "modules:\n- {name: platform, depends: []}\n- {name: ident, depends: [platform]}\n- {name: issues, depends: [platform, ident]}\n"

func up(mod, phase string, extra string) string {
	return "-- +module: " + mod + "\n-- +phase: " + phase + "\n" + extra + "-- +goose Up\nCREATE TABLE " + mod + "_t (id int);\n"
}

func tree(files map[string]string) fstest.MapFS {
	m := fstest.MapFS{"modules.yaml": {Data: []byte(testModules)}}
	for p, c := range files {
		m[p] = &fstest.MapFile{Data: []byte(c)}
	}
	return m
}

func baseTree() fstest.MapFS {
	return tree(map[string]string{
		"issues/20260301000000_a.sql":     up("issues", "expand", ""),
		"platform/20260101000000_s.sql":   up("platform", "expand", ""),
		"ident/20260201000000_a.sql":      up("ident", "expand", ""),
		"issues/20260102000000_early.sql": strings.ReplaceAll(up("issues", "expand", ""), "issues_t", "issues_early"),
	})
}

func (s *fakeStore) DropInvalidIndexes(_ context.Context, names []string) error {
	s.log("drop-invalid %v", names)
	return nil
}
