package vocab

import (
	"encoding/json"
	"fmt"
	"sort"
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

var permSpec = Spec{
	Inline: []string{"catalog_version", "role_codes", "role_member_type"}, Blocks: []string{"entitlement_keys", "dynamic_families", "atoms"},
	Required: []string{"atoms", "entitlement_keys"}, Records: "atoms", KeyCol: "id", Rows: "entitlement_keys",
	Columns: set("id", "group", "description", "scopes", "conds", "member_types", "plan", "audit", "guards", "requires", "grants",
		"sources", "baseline", "instance", "dynamic", "phase", "setting_gate", "updated_from"),
}

// ParsePermissions reads permissions.merged.yaml: entitlement keys and atoms, both sorted.
func ParsePermissions(file string, src []byte) (Catalog, error) {
	var c Catalog
	sc, err := Scan(file, src, permSpec)
	if err != nil {
		return c, err
	}
	for _, row := range sc.Rows {
		var m map[string]string
		if err := json.Unmarshal([]byte(row.Raw), &m); err != nil || m["key"] == "" {
			return c, &ParseError{file, row.Line, "bad entitlement row: " + row.Raw}
		}
		c.Entitlements = append(c.Entitlements, Entitlement{m["key"], m["min_plan"]})
	}
	if len(sc.Records) == 0 || len(c.Entitlements) == 0 {
		return c, &ParseError{file, 1, "atoms: or entitlement_keys: section has no records"}
	}
	c.Atoms, err = decodeAtoms(file, sc.Records)
	sort.Slice(c.Entitlements, func(i, j int) bool { return c.Entitlements[i].Key < c.Entitlements[j].Key })
	return c, err
}

func decodeAtoms(file string, recs []Record) ([]Atom, error) {
	seen := map[string]int{}
	out := make([]Atom, 0, len(recs))
	for _, r := range recs {
		a, err := decodeAtom(file, r)
		if err != nil {
			return nil, err
		}
		if first, dup := seen[a.ID]; dup {
			return nil, &ParseError{file, r.Line, fmt.Sprintf("duplicate atom %q (first at line %d)", a.ID, first)}
		}
		seen[a.ID] = r.Line
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
