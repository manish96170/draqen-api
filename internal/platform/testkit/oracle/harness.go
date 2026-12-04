// Package oracle is the visibility oracle: for every registered endpoint a hidden resource must answer exactly like a nonexistent one
// (F00-U57). The harness is generic; F04, F07, F19 and F28 register their endpoints, and a registry that is empty, or an endpoint without a
// usable hidden fixture, fails the run (fail closed).
package oracle

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// Request is one call of an endpoint under test.
type Request struct {
	Method string
	Path   string
	Header http.Header
	Body   []byte
}

// Response is what the endpoint answered.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Doer sends a request to the system under test.
type Doer func(ctx context.Context, r Request) (Response, error)

// Endpoint is one registration. There is no per-endpoint header exemption (see ignoredHeaders).
type Endpoint struct {
	Name      string
	Synthetic bool
	Do        Doer
	Fixture   *Fixture
}

// Registry holds the endpoints; a rejected registration is remembered so Run fails even if the caller ignored the error.
type Registry struct {
	mu       sync.Mutex
	eps      []Endpoint
	rejected []Finding
}

// Register validates and adds an endpoint.
func (r *Registry) Register(e Endpoint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.validate(e); err != nil {
		r.rejected = append(r.rejected, Finding{Endpoint: e.Name, Kind: KindFixture, Detail: err.Error()})
		return err
	}
	e.Fixture = e.Fixture.freeze()
	r.eps = append(r.eps, e)
	return nil
}

func (r *Registry) validate(e Endpoint) error {
	switch {
	case e.Name == "":
		return fmt.Errorf("endpoint without a name")
	case e.Do == nil:
		return fmt.Errorf("endpoint has no Doer")
	case e.Fixture == nil:
		return fmt.Errorf("endpoint registered without a hidden fixture")
	}
	if err := e.Fixture.validate(); err != nil {
		return err
	}
	for _, o := range r.eps {
		if o.Name == e.Name {
			return fmt.Errorf("endpoint %q registered twice", e.Name)
		}
	}
	return nil
}

// Options: Now is the clock for timing (a fake in tests); Samples is the number of request pairs (default 5); StrictTiming makes a timing class
// difference fail; AllowEmpty is for self-tests only; RequireReal fails when every endpoint is synthetic (switch on once F04-U36 registers).
type Options struct {
	Now          func() time.Time
	Samples      int
	StrictTiming bool
	AllowEmpty   bool
	RequireReal  bool
}

// Run compares every registered endpoint and returns the report; it never panics on a failing endpoint.
func Run(ctx context.Context, r *Registry, o Options) Report {
	r.mu.Lock()
	eps := append([]Endpoint(nil), r.eps...)
	rep := Report{Findings: append([]Finding(nil), r.rejected...)}
	r.mu.Unlock()
	if o.Now == nil {
		o.Now = clock.System().Now
	}
	if o.Samples <= 0 {
		o.Samples = 5
	}
	for _, e := range eps {
		fs, ok := runOne(ctx, e, o)
		rep.Findings = append(rep.Findings, fs...)
		if ok {
			rep.Compared++
			if e.Synthetic {
				rep.Synthetic++
			}
		}
	}
	switch {
	case rep.Compared == 0 && !o.AllowEmpty:
		rep.Findings = append(rep.Findings, Finding{Kind: KindEmpty, Detail: "no endpoint was compared; an oracle that compares nothing proves nothing"})
	case o.RequireReal && rep.Compared == rep.Synthetic:
		rep.Findings = append(rep.Findings, Finding{Kind: KindReal, Detail: "only synthetic endpoints were compared"})
	}
	return rep
}
