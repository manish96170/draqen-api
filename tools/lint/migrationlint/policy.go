package main

import (
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// canonTenant is the policy expression of DEC-1 (data-model/01 4.5): an unset or empty setting matches no row.
const canonTenant = "workspace_id = nullif ( current_setting ( 'app.workspace_id' , true ) , '' ) : : uuid"

type policy struct {
	name        string
	cmd         string
	roles       []string
	using, chk  []sqlscan.Token
	hasUsing    bool
	hasChk      bool
	restrictive bool // AS RESTRICTIVE: ANDed with the permissive policies, so it can only narrow access (it never counts as the tenant policy)
}

func sig(t []sqlscan.Token) string {
	for len(t) > 1 && t[0].Kind == sqlscan.Punct && t[0].Text == "(" && t[len(t)-1].Text == ")" {
		if in, after := parens(t, 0); after == len(t) {
			t = in
		} else {
			break
		}
	}
	var w []string
	for _, k := range t {
		if k.Kind == sqlscan.String {
			w = append(w, "'"+k.Text+"'")
		} else {
			w = append(w, k.Text)
		}
	}
	return strings.Join(w, " ")
}

// parsePolicy reads CREATE POLICY name ON table [AS ...] [FOR cmd] [TO roles] [USING (...)] [WITH CHECK (...)].
func parsePolicy(t []sqlscan.Token) (policy, string) {
	var p policy
	name, j := qname(t, 2)
	if word(t, j) != "on" {
		return p, ""
	}
	p.name = name
	table, i := qname(t, j+1)
	for i < len(t) {
		switch w := word(t, i); {
		case w == "as":
			p.restrictive, i = word(t, i+1) == "restrictive", i+2
		case w == "for":
			p.cmd, i = word(t, i+1), i+2
		case w == "to":
			p.roles, i = nameList(t, i+1)
		case w == "using":
			p.using, i = parens(t, i+1)
			p.hasUsing = true
		case w == "with" && word(t, i+1) == "check":
			p.chk, i = parens(t, i+2)
			p.hasChk = true
		default:
			return p, table
		}
	}
	return p, table
}

func (p policy) forApp() bool {
	if len(p.roles) == 0 {
		return true
	}
	for _, r := range p.roles {
		if r == "public" || r == "draqen_app" {
			return true
		}
	}
	return false
}

// canonical reports whether the policy is a complete DEC-1 tenant policy for every command.
func (p policy) canonical() bool {
	cmdOK := p.cmd == "" || p.cmd == "all"
	return !p.restrictive && p.forApp() && cmdOK && p.hasUsing && sig(p.using) == canonTenant && (!p.hasChk || sig(p.chk) == canonTenant)
}

// scoped reports whether a policy that is not canonical cannot widen access: it is limited to named non-app roles (explicit privileged policies) or it is
// restrictive (ANDed with the permissive ones; F00-U65 uses it for the per-user rule of user_cursors).
func (p policy) scoped() bool { return !p.forApp() || p.restrictive }
