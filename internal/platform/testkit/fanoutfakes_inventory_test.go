package testkit

import (
	"go/ast"
	"testing"
)

// The fanout package has no interface (ForEach is a function), so the interface inventory cannot see it. This pins the exported surface:
// a new or removed exported identifier fails here until the fake and this list are reviewed together with the F00 owners.
func TestFanoutExportedSurfaceHasAFake(t *testing.T) {
	want := map[string]string{
		"ForEach": "FanOut.ForEach (assert: fanout.ForEachFunc)", "ForEachFunc": "assertion type", "Options": "data", "Result": "data",
		"SkipReason": "data", "ErrNotImplemented": "stub error", "DefaultParallel": "const", "BreakerThreshold": "const",
		"BreakerOpenFor": "const", "DefaultPlacementTimeout": "const", "PlacementContext": "used by FanOut.one", "SkipNone": "const", "SkipIdle": "const", "SkipBreakerOpen": "const", "SkipCanceled": "const",
	}
	got := map[string]bool{}
	for _, f := range parseDir(t, "../fanout", notTest) {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.IsExported() {
					got[d.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					switch s := sp.(type) {
					case *ast.TypeSpec:
						got[s.Name.Name] = s.Name.IsExported()
					case *ast.ValueSpec:
						for _, n := range s.Names {
							got[n.Name] = n.IsExported()
						}
					}
				}
			}
		}
	}
	for n, ok := range got {
		if _, listed := want[n]; ok && !listed {
			t.Errorf("fanout.%s is exported but not in the testkit inventory", n)
		}
	}
	for n := range want {
		if !got[n] {
			t.Errorf("inventory lists fanout.%s which no longer exists", n)
		}
	}
}
