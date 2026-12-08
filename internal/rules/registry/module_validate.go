package registry

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/manish96170/draqen-api/internal/rules/smart"
)

var (
	triggerID = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	actionID  = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$`)
	leafTypes = map[string]bool{"string": true, "integer": true, "number": true, "boolean": true, "uuid": true, "timestamp": true, "list": true, "object": true, "any": true}
)

// checkSpec reports every problem of s, in declaration order.
func checkSpec(s Spec) error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf("registry: "+format, a...)) }
	roots := map[string]bool{}
	for _, n := range s.Namespaces {
		checkNamespace(n, roots, add)
	}
	seen := map[string]bool{}
	for _, t := range s.Triggers {
		checkTrigger(t, seen, roots, add)
	}
	seen = map[string]bool{}
	for _, a := range s.Actions {
		checkAction(a, seen, add)
	}
	seen = map[string]bool{}
	for _, f := range s.Filters {
		if !validIdent(f) || seen[f] {
			add("filter %q is empty, malformed or duplicated", f)
		}
		seen[f] = true
	}
	return errors.Join(errs...)
}

func checkNamespace(n NamespaceSpec, roots map[string]bool, add func(string, ...any)) {
	switch {
	case !smart.IsRoot(n.Name):
		add("namespace %q is not a smart-value root", n.Name)
	case roots[n.Name]:
		add("duplicate namespace %q", n.Name)
	case n.LabelKey == "":
		add("namespace %q has no label key", n.Name)
	}
	roots[n.Name] = true
	seen := map[string]bool{}
	for _, l := range n.Leaves {
		p, err := parsePattern(l.Path)
		switch {
		case err != nil:
			add("namespace %q: %v", n.Name, err)
		case p.toks[0] != n.Name:
			add("leaf %q is outside namespace %q", l.Path, n.Name)
		case seen[l.Path]:
			add("duplicate leaf %q", l.Path)
		case !leafTypes[l.Type]:
			add("leaf %q has unknown type %q", l.Path, l.Type)
		case l.Taint != smart.CustomerSafe && l.Taint != smart.Internal:
			add("leaf %q has an unknown taint", l.Path)
		}
		seen[l.Path] = true
	}
	if len(n.Leaves) == 0 {
		add("namespace %q has no leaves", n.Name)
	}
}

func checkTrigger(t TriggerSpec, seen, roots map[string]bool, add func(string, ...any)) {
	switch {
	case !triggerID.MatchString(t.ID):
		add("trigger id %q is malformed", t.ID)
	case seen[t.ID]:
		add("duplicate trigger %q", t.ID)
	case t.LabelKey == "" || t.SubjectType == "" || len(t.Events) == 0:
		add("trigger %q needs a label key, a subject type and events", t.ID)
	case !validPhase(t.Phase, t.Entitlement):
		add("trigger %q: phase %q needs entitlement loops", t.ID, t.Phase)
	}
	seen[t.ID] = true
	for _, ns := range t.Namespaces {
		if !roots[strings.SplitN(ns, ".", 2)[0]] {
			add("trigger %q names unknown namespace %q", t.ID, ns)
		}
	}
	keys := map[string]bool{}
	for _, f := range t.Filters {
		if f.Key == "" || f.Type == "" || keys[f.Key] {
			add("trigger %q has a malformed or duplicate filter %q", t.ID, f.Key)
		}
		keys[f.Key] = true
	}
}

func checkAction(a ActionSpec, seen map[string]bool, add func(string, ...any)) {
	switch {
	case !actionID.MatchString(a.ID):
		add("action id %q is malformed", a.ID)
	case seen[a.ID]:
		add("duplicate action %q", a.ID)
	case a.LabelKey == "" || a.Kind != "rule" && a.Kind != "loop":
		add("action %q needs a label key and kind rule or loop", a.ID)
	case !validPhase(a.Phase, a.Entitlement):
		add("action %q: phase %q needs entitlement loops", a.ID, a.Phase)
	}
	seen[a.ID] = true
}

func validPhase(p Phase, entitlement string) bool {
	return p == PhaseLaunch || p == PhaseLoops && entitlement == "loops"
}
