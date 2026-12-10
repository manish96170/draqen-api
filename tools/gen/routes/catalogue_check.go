package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// permCatalogue is the part of the vendored permission catalogue the contract check needs.
type permCatalogue struct {
	Entitlements []struct {
		Key string `yaml:"key"`
	} `yaml:"entitlement_keys"`
	Families []struct {
		Regex string `yaml:"regex"`
	} `yaml:"dynamic_families"`
	Atoms []struct {
		ID string `yaml:"id"`
	} `yaml:"atoms"`
}

// checkCatalogue reports every x-permissions atom and x-entitlement key that the catalogue does not define.
// The special values "none" (public operations) and "authenticated" (any signed-in user, no atom) and dynamic-family atoms
// (field.<key>.edit) are accepted; the shape rules for the special values are checked when the contract is parsed (perm.go).
func checkCatalogue(entries []Entry, catalogue []byte) ([]string, error) {
	var c permCatalogue
	if err := yaml.Unmarshal(catalogue, &c); err != nil {
		return nil, err
	}
	atoms, ents := map[string]bool{permNone: true, permAuthenticated: true}, map[string]bool{}
	for _, a := range c.Atoms {
		atoms[a.ID] = true
	}
	for _, e := range c.Entitlements {
		ents[e.Key] = true
	}
	var fams []*regexp.Regexp
	for _, f := range c.Families {
		re, err := regexp.Compile(strings.ReplaceAll(f.Regex, "|*)", `|\*)`))
		if err != nil {
			return nil, fmt.Errorf("dynamic family %q: %w", f.Regex, err)
		}
		fams = append(fams, re)
	}
	var out []string
	for _, e := range entries {
		for _, a := range e.Route.Permissions {
			if !atoms[a] && !matchesAny(fams, a) {
				out = append(out, fmt.Sprintf("%s: x-permissions atom %q is not in the permission catalogue", e.Meta.OperationID, a))
			}
		}
		if k := e.Route.Entitlement; k != "" && !ents[k] {
			out = append(out, fmt.Sprintf("%s: x-entitlement %q is not an entitlement key of the catalogue", e.Meta.OperationID, k))
		}
	}
	sort.Strings(out)
	return out, nil
}

func matchesAny(res []*regexp.Regexp, s string) bool {
	for _, re := range res {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}
