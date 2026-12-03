package main

import (
	"fmt"
	"sort"
	"strings"
)

// model is the lint's final picture of the tree, as lines that the database test compares with the catalogs of a really migrated database.
type model struct{ Definers, Partitions []string }

func buildModel(fns *fnState, tbl *tblState) model {
	var m model
	for _, f := range fns.m {
		if !f.definer {
			continue
		}
		var gs []string
		for g := range f.grantees {
			if g != f.owner {
				gs = append(gs, g)
			}
		}
		sort.Strings(gs)
		m.Definers = append(m.Definers, fmt.Sprintf("%s|%s|%t|%s", strings.TrimPrefix(f.key, "public."), f.owner, f.public, strings.Join(gs, ",")))
	}
	for n := range tbl.parts {
		m.Partitions = append(m.Partitions, fmt.Sprintf("%s|%t|%d", n, tbl.enabled[n] && tbl.forced[n], len(tbl.policies[n])))
	}
	sort.Strings(m.Definers)
	sort.Strings(m.Partitions)
	return m
}
