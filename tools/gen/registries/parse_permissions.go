package main

import "gopkg.in/yaml.v3"

// Permission is one permission atom a module owns.
type Permission struct {
	Module, Atom, Entitlement string
	Src                       Source
}

var permFields = map[string]bool{"atom": true, "entitlement": true}

func parsePermissions(file, module string, seq *yaml.Node, v Vocab) ([]Permission, []error) {
	var errs []error
	var out []Permission
	for _, item := range seq.Content {
		f, es := fields(file, item, permFields)
		errs = append(errs, es...)
		p := Permission{Module: module, Src: Source{file, item.Line}}
		p.Atom = str(file, f, "atom", true, &errs)
		p.Entitlement = str(file, f, "entitlement", false, &errs)
		if p.Atom != "" && !v.Atoms[p.Atom] {
			errs = append(errs, errAt(file, f["atom"].Line, "unknown permission atom %q (not in the permission catalogue)", p.Atom))
		}
		if p.Entitlement != "" && !v.Entitlements[p.Entitlement] {
			errs = append(errs, errAt(file, f["entitlement"].Line, "unknown entitlement key %q", p.Entitlement))
		}
		out = append(out, p)
	}
	return out, errs
}
