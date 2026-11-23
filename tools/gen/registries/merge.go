package main

import "sort"

// finish rejects duplicate keys across (and within) modules and sorts every table.
func finish(r *Registry) []error {
	var errs []error
	owner := map[string]Source{}
	dup := func(kind, key string, src Source, id string) {
		if first, ok := owner[id]; ok {
			errs = append(errs, errAt(src.File, src.Line, "duplicate %s %q (first declared at %s)", kind, key, first))
			return
		}
		owner[id] = src
	}
	for _, p := range r.Permissions {
		dup("permission atom", p.Atom, p.Src, "p:"+p.Atom)
	}
	for _, s := range r.Settings {
		dup("setting key", s.Key, s.Src, "s:"+s.Key)
	}
	for _, d := range r.Events {
		id := "e:" + d.Role + ":" + d.Type
		if d.Role == "consume" {
			id += ":" + d.Module
		}
		dup(map[string]string{"emit": "event emitter", "consume": "event consumer"}[d.Role], d.Type, d.Src, id)
	}
	sort.Slice(r.Permissions, func(i, j int) bool { return r.Permissions[i].Atom < r.Permissions[j].Atom })
	sort.Slice(r.Settings, func(i, j int) bool { return r.Settings[i].Key < r.Settings[j].Key })
	sort.Slice(r.Events, func(i, j int) bool {
		a, b := r.Events[i], r.Events[j]
		if a.Type != b.Type {
			return a.Type < b.Type
		}
		if a.Role != b.Role {
			return a.Role < b.Role
		}
		return a.Module < b.Module
	})
	return errs
}
