package main

import "gopkg.in/yaml.v3"

// EventDecl says a module emits or consumes one catalogue event.
type EventDecl struct {
	Module, Type, Role string
	Src                Source
}

func parseEvents(file, module string, seq *yaml.Node, v Vocab) ([]EventDecl, []error) {
	var errs []error
	var out []EventDecl
	for _, item := range seq.Content {
		f, es := fields(file, item, map[string]bool{"type": true, "role": true})
		errs = append(errs, es...)
		d := EventDecl{Module: module, Src: Source{file, item.Line}}
		d.Type = str(file, f, "type", true, &errs)
		d.Role = str(file, f, "role", true, &errs)
		if d.Type != "" && !v.Events[d.Type] {
			errs = append(errs, errAt(file, f["type"].Line, "unknown event type %q (not in the event catalogue)", d.Type))
		}
		if d.Role != "" && d.Role != "emit" && d.Role != "consume" {
			errs = append(errs, errAt(file, f["role"].Line, "role %q must be emit or consume", d.Role))
		}
		out = append(out, d)
	}
	return out, errs
}
