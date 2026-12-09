package conformance

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

// T is the part of *testing.T the suites use. *testing.T satisfies it; the mutation tests of this package use a recorder.
type T interface {
	Helper()
	Cleanup(func())
	TempDir() string
	Errorf(format string, args ...any)
	Fatalf(format string, args ...any)
	Skipf(format string, args ...any)
}

// Factory returns a fresh, empty subject for one case. Register cleanups with t.Cleanup.
type Factory[S any] func(t T) S

// Case is one named behaviour. Needs are flags the adapter must declare; Lacks are flags it must not declare (refusal checks).
type Case[S any] struct {
	Name  string
	Needs []ports.Cap
	Lacks []ports.Cap
	Run   func(t T, s S)
}

// runner starts a named sub-case. *testing.T adapts through tRunner; the mutation tests pass a recorder.
type runner interface {
	Run(name string, fn func(t T))
}

func execute[S any](r runner, f Factory[S], caps func(S) ports.Caps, cases []Case[S]) {
	for _, c := range cases {
		r.Run(c.Name, func(t T) {
			s := f(t)
			cp := caps(s)
			for _, n := range c.Needs {
				if !cp.Has(n) {
					t.Skipf("capability %s is not declared", n)
				}
			}
			for _, n := range c.Lacks {
				if cp.Has(n) {
					t.Skipf("capability %s is declared: the refusal does not apply", n)
				}
			}
			c.Run(t, s)
		})
	}
}

func bg() context.Context { return context.Background() }

// uniq returns a short random token for key prefixes, so a case never sees another case's objects in a shared emulator bucket.
func uniq() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func kindIs(t T, err error, want ports.Kind) {
	t.Helper()
	if ports.KindOf(err) != want {
		t.Errorf("got %v, want kind %s", err, want)
	}
}

func noErr(t T, err error, what string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

func probeAndCaps(t T, a ports.Adapter, flags, limits []ports.Cap) {
	t.Helper()
	if !ports.ValidProvider(a.Provider()) {
		t.Errorf("provider name %q is not valid", a.Provider())
	}
	if err := a.Caps().Validate(flags, limits); err != nil {
		t.Errorf("caps: %v", err)
	}
	if err := ports.ProbeWithin(bg(), a); err != nil {
		t.Errorf("probe: %v", err)
	}
}

var eventually = 2 * time.Second
