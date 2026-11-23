package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Roles are the 12 built-in role codes in grant-matrix order.
var Roles = [12]string{"OW", "AD", "DV", "DL", "QA", "PM", "SA", "SL", "VW", "CA", "CU", "GU"}

// Atom is one permission atom from permissions.merged.yaml.
type Atom struct {
	ID, Group, Plan, Audit, SettingGate, Phase string
	Scopes, Conds, MemberTypes, Requires       []string
	Baseline, Instance, Dynamic                bool
	Grants                                     [12]string
	Line                                       int // first line of the record in the merged YAML
}

// Entitlement is a plan feature key.
type Entitlement struct{ Key, MinPlan string }

// Catalog is the parsed permission catalogue.
type Catalog struct {
	Atoms        []Atom
	Entitlements []Entitlement
}

type parseError struct {
	File string
	Line int
	Msg  string
}

func (e *parseError) Error() string { return fmt.Sprintf("%s:%d: %s", e.File, e.Line, e.Msg) }

type record struct {
	line   int
	fields map[string]field
}

type field struct {
	line int
	raw  string
}

var known = map[string]bool{
	"id": true, "group": true, "description": true, "scopes": true, "conds": true, "member_types": true,
	"plan": true, "audit": true, "guards": true, "requires": true, "grants": true, "sources": true,
	"baseline": true, "instance": true, "dynamic": true, "phase": true, "setting_gate": true,
	"updated_from": true,
}

func parse(file string, src []byte) (Catalog, error) {
	var recs []record
	var c Catalog
	section := ""
	seenSec := map[string]int{}
	for i, ln := range strings.Split(string(src), "\n") {
		n := i + 1
		switch {
		case ln == "" || strings.HasPrefix(ln, "#"):
		case !strings.HasPrefix(ln, " "):
			section = strings.TrimSuffix(ln, ":")
			if strings.Contains(ln, ": ") {
				section = ""
			}
			if first, dup := seenSec[section]; dup && section != "" {
				return c, &parseError{file, n, fmt.Sprintf("duplicate %s: section (first at line %d)", section, first)}
			}
			seenSec[section] = n
		case section == "entitlement_keys":
			var m map[string]string
			if err := json.Unmarshal([]byte(strings.TrimPrefix(ln, "  - ")), &m); err != nil || m["key"] == "" {
				return c, &parseError{file, n, "bad entitlement row: " + strings.TrimSpace(ln)}
			}
			c.Entitlements = append(c.Entitlements, Entitlement{m["key"], m["min_plan"]})
		case section != "atoms":
		case strings.HasPrefix(ln, "  - id: "):
			recs = append(recs, record{line: n, fields: map[string]field{"id": {n, ln[len("  - id: "):]}}})
		case strings.HasPrefix(ln, "    ") && len(recs) > 0:
			k, v, ok := strings.Cut(strings.TrimSpace(ln), ": ")
			if !ok || !known[k] {
				return c, &parseError{file, n, "unknown column or bad line format: " + strings.TrimSpace(ln)}
			}
			if prev, dup := recs[len(recs)-1].fields[k]; dup {
				return c, &parseError{file, n, fmt.Sprintf("duplicate column %s (first at line %d)", k, prev.line)}
			}
			recs[len(recs)-1].fields[k] = field{n, v}
		default:
			return c, &parseError{file, n, "unknown line format: " + strings.TrimSpace(ln)}
		}
	}
	for _, req := range []string{"atoms", "entitlement_keys"} {
		if _, ok := seenSec[req]; !ok {
			return c, &parseError{file, 1, "missing required " + req + ": section"}
		}
	}
	if len(recs) == 0 || len(c.Entitlements) == 0 {
		return c, &parseError{file, 1, "atoms: or entitlement_keys: section has no records"}
	}
	atoms, err := decodeAtoms(file, recs)
	c.Atoms = atoms
	sort.Slice(c.Entitlements, func(i, j int) bool { return c.Entitlements[i].Key < c.Entitlements[j].Key })
	return c, err
}

var (
	auditVals  = map[string]bool{"none": true, "log": true, "security": true}
	scopeVals  = map[string]bool{"workspace": true, "team": true, "project": true, "issue_type": true, "customer": true, "label": true, "instance": true}
	memberVals = map[string]bool{"internal": true, "customer": true, "guest": true}
)

func decodeAtoms(file string, recs []record) ([]Atom, error) {
	seen := map[string]int{}
	out := make([]Atom, 0, len(recs))
	for _, r := range recs {
		a, err := decodeAtom(file, r)
		if err != nil {
			return nil, err
		}
		if first, dup := seen[a.ID]; dup {
			return nil, &parseError{file, r.line, fmt.Sprintf("duplicate atom %q (first at line %d)", a.ID, first)}
		}
		seen[a.ID] = r.line
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
