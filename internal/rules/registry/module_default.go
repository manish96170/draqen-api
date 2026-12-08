package registry

import "sync"

var (
	defOnce sync.Once
	defReg  *Registry
)

// DefaultSpec is the launch content of the registries: ten triggers, the nine actions of v1, the nine namespaces and the filters.
func DefaultSpec() Spec {
	return Spec{Triggers: defaultTriggers(), Actions: defaultActions(), Namespaces: defaultNamespaces(), Filters: defaultFilters()}
}

// Default returns the launch registry. The content is static and covered by tests, so a build error is a programming error.
func Default() *Registry {
	defOnce.Do(func() {
		r, err := Build(DefaultSpec())
		if err != nil {
			panic(err)
		}
		defReg = r
	})
	return defReg
}
