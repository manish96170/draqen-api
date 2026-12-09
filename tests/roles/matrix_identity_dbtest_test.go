//go:build dbtest

package roles

import (
	_ "embed"
	"strings"
)

//go:embed testdata/identity_grants.tsv
var identityGrants string

// identityColList expands one cell of identity_grants.tsv (all, except:a,b, a,b or -) against the columns of the table.
func identityColList(all []string, cell string) []string {
	switch {
	case cell == "-" || cell == "":
		return nil
	case cell == "all":
		return all
	case strings.HasPrefix(cell, "except:"):
		var out []string
		for _, c := range all {
			if !strings.Contains(","+cell[7:]+",", ","+c+",") {
				out = append(out, c)
			}
		}
		return out
	}
	return strings.Split(cell, ",")
}

// F02-48: grant matrix rows of the identity tables. draqen_app holds exactly the column privileges of identity_grants.tsv; DELETE is table level; no other runtime role holds a
// table privilege. TestEveryRelationIsAccountedFor needs a row for every relation, and these rows are also what TestGrantMatrix checks.
func init() {
	cols := map[string][]string{}
	for _, f := range parseTSV(identityColumns, 6) {
		cols[f[0]] = append(cols[f[0]], f[1])
	}
	for _, g := range parseTSV(identityGrants, 5) {
		t := g[0]
		for i, priv := range []string{"SELECT", "INSERT", "UPDATE"} {
			allowed := map[string]bool{}
			for _, c := range identityColList(cols[t], g[1+i]) {
				allowed[c] = true
			}
			for _, c := range cols[t] {
				matrix = append(matrix, want{"draqen_app", t, priv, c, allowed[c]})
			}
		}
		matrix = append(matrix, want{role: "draqen_app", rel: t, priv: "DELETE", allowed: g[4] == "yes"})
		for _, r := range []string{"draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_definer"} {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
				matrix = append(matrix, want{role: r, rel: t, priv: priv})
			}
		}
	}
}
