package customers

import (
	"slices"
)

func (f *fakeFX) live() []*fakeCust {
	var out []*fakeCust
	for _, c := range f.Custs {
		if !c.Deleted && c.ARR != nil {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeFX) missing(base string, have []string) []string {
	set := map[string]bool{}
	for _, c := range f.live() {
		if c.Cur != base && !slices.Contains(have, c.Cur) {
			set[c.Cur] = true
		}
	}
	out := []string{}
	for c := range set {
		out = append(out, c)
	}
	slices.Sort(out)
	return out
}
