package main

import (
	"strconv"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// memberships is the closed set of role grants of DEC-1 (data-model/01 4.5), granted role -> members. Anything else,
// notably membership in neon_superuser or a pg_* role, is refused.
var memberships = map[string][]string{
	"draqen_app":               {"draqen_worker", "draqen_system"},
	"draqen_security_assign":   {"draqen_app"},
	"draqen_bulk_import":       {"draqen_worker"},
	"draqen_security_override": {"draqen_worker"},
	"draqen_support_access":    {"draqen_worker"},
}

var noLogin = map[string]bool{"draqen_bulk_import": true, "draqen_security_assign": true, "draqen_security_override": true, "draqen_support_access": true, "draqen_definer": true}
var noInherit = map[string]bool{"draqen_worker": true, "draqen_system": true, "draqen_rollup": true, "draqen_instance": true}
var plainOpts = map[string]bool{"nosuperuser": true, "nobypassrls": true, "nocreatedb": true, "nocreaterole": true, "noreplication": true, "login": true, "nologin": true, "inherit": true, "noinherit": true, "with": true}

func allowedGrant(role, member string) bool {
	for _, m := range memberships[role] {
		if m == member {
			return true
		}
	}
	return false
}

func nameAt(t []sqlscan.Token, i int) (string, int) {
	if i < len(t) && (t[i].Kind == sqlscan.Word || t[i].Kind == sqlscan.Ident) {
		return t[i].Text, i + 1
	}
	return "", i
}

// nameList reads role names separated by commas from i.
func nameList(t []sqlscan.Token, i int) ([]string, int) {
	var out []string
	for {
		n, j := nameAt(t, i)
		if n == "" {
			return nil, i
		}
		out = append(out, n)
		if j < len(t) && t[j].Kind == sqlscan.Punct && t[j].Text == "," {
			i = j + 1
			continue
		}
		return out, j
	}
}

// checkRole validates CREATE or ALTER ROLE|USER|GROUP against a closed grammar and returns the first problem.
func checkRole(t []sqlscan.Token) string {
	create := word(t, 0) == "create"
	name, i := nameAt(t, 2)
	if name == "" {
		return "role name is not a plain identifier"
	}
	for i < len(t) {
		w := word(t, i)
		switch {
		case plainOpts[w]:
			i++
			if w == "login" && noLogin[name] || w == "inherit" && noInherit[name] {
				return "mode role " + name + " must keep NOLOGIN or NOINHERIT"
			}
		case w == "connection" && word(t, i+1) == "limit" && i+2 < len(t) && t[i+2].Kind == sqlscan.Number:
			i += 3
		case w == "valid" && word(t, i+1) == "until" && i+2 < len(t) && t[i+2].Kind == sqlscan.String:
			i += 3
		case w == "password" && word(t, i+1) == "null":
			i += 2
		case create && w == "in" && (word(t, i+1) == "role" || word(t, i+1) == "group"):
			var gs []string
			if gs, i = nameList(t, i+2); gs == nil {
				return "unreadable IN ROLE list"
			}
			for _, g := range gs {
				if !allowedGrant(g, name) {
					return "membership of " + name + " in " + g + " is not in the DEC-1 matrix"
				}
			}
		case create && (w == "role" || w == "user"):
			var ms []string
			if ms, i = nameList(t, i+1); ms == nil {
				return "unreadable ROLE list"
			}
			for _, m := range ms {
				if !allowedGrant(name, m) {
					return "membership of " + m + " in " + name + " is not in the DEC-1 matrix"
				}
			}
		default:
			return "option " + strconv.Quote(t[i].Text) + " is not allowed (SUPERUSER, BYPASSRLS, CREATEROLE, CREATEDB, REPLICATION, ADMIN, PASSWORD, SET and renames are refused)"
		}
	}
	return ""
}

// checkRoleGrant validates GRANT role[, ...] TO member[, ...] [WITH SET|INHERIT TRUE|FALSE]; ADMIN and GRANTED BY are refused.
func checkRoleGrant(t []sqlscan.Token) string {
	gs, i := nameList(t, 1)
	if gs == nil || word(t, i) != "to" {
		return "unreadable role grant"
	}
	ms, i := nameList(t, i+1)
	if ms == nil {
		return "unreadable role grant"
	}
	for _, g := range gs {
		for _, m := range ms {
			if !allowedGrant(g, m) {
				return "granting " + g + " to " + m + " is not in the DEC-1 matrix"
			}
		}
	}
	if i == len(t) {
		return ""
	}
	if word(t, i) != "with" {
		return "grant option or GRANTED BY is refused"
	}
	for i++; i+1 < len(t); i += 3 {
		if o := word(t, i); (o != "set" && o != "inherit") || (word(t, i+1) != "true" && word(t, i+1) != "false") || (i+2 < len(t) && t[i+2].Text != ",") {
			return "only WITH SET and INHERIT TRUE or FALSE are allowed"
		}
	}
	if i < len(t) {
		return "only WITH SET and INHERIT TRUE or FALSE are allowed"
	}
	return ""
}
