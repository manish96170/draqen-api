package conformance

import "testing"

type tRunner struct{ t *testing.T }

func (r tRunner) Run(name string, fn func(T)) { r.t.Run(name, func(t *testing.T) { fn(t) }) }
