package platform

import (
	"fmt"
	"sort"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
)

var registered = map[string]bootstrap.Module{}

// register adds m to the registry; it panics on a duplicate Name so two lanes cannot silently register the same module. Each module lands
// by adding its own file register_<module>.go with an init that calls register, so no shared file is edited (lane-proofing).
func register(m bootstrap.Module) {
	if _, dup := registered[m.Name()]; dup {
		panic(fmt.Sprintf("platform: module %q registered twice", m.Name()))
	}
	registered[m.Name()] = m
}

// Modules returns the modules every binary registers, ordered by Name (a stable order independent of init order).
func Modules() []bootstrap.Module {
	out := make([]bootstrap.Module, 0, len(registered))
	for _, m := range registered {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}
