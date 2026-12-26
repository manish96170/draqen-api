// kb:authoring

package article

func hasAny(have []string, want ...string) bool {
	for _, h := range have {
		for _, w := range want {
			if h == w {
				return true
			}
		}
	}
	return false
}

func hasType(evs []pending, typ string) bool {
	for _, e := range evs {
		if e.typ == typ {
			return true
		}
	}
	return false
}
