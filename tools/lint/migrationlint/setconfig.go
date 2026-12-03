package main

import (
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// setContextVersions are the migration versions that may define app.set_context, the only function allowed to call set_config
// (data-model/01 3.0.1, F00 U58). F00-U66 (20260101000610) replaces the body with the real epoch reads (owner review).
var setContextVersions = map[int64]bool{20260101000500: true, 20260101000610: true}

// typeAlias folds the spellings of the same type so a definition and a GRANT/REVOKE signature compare equal.
var typeAlias = map[string]string{"int": "integer", "int4": "integer", "int8": "bigint", "int2": "smallint", "bool": "boolean", "float8": "double", "float4": "real"}

const setContextSignature = "uuid,uuid,text,text,uuid,boolean"

// setContextGUCs are the transaction GUCs app.set_context may set; anything else (a typo, a forged name) is refused.
var setContextGUCs = []string{"app.workspace_id", "app.user_id", "app.member_type", "app.actor_type", "app.view_as_session_id", "app.is_admin"}

// createsSetContext reports whether t is CREATE [OR REPLACE] FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean) in one of the allowed
// migrations. A function of the same name with another argument list (an overload), or the same function redefined in another file, is not.
func createsSetContext(t []sqlscan.Token, f migrate.File) bool {
	if !setContextVersions[int64(f.Version)] {
		return false
	}
	for i := 1; i+1 < len(t); i++ {
		if t[i].Is("function") && t[0].Is("create") {
			n, j := qname(t, i+1)
			return n == "app.set_context" && argTypes(t, j) == setContextSignature
		}
	}
	return false
}

// argTypes returns the comma-joined last word of each top-level parameter of the list that opens at t[i] ("" when it is not a parameter list).
func argTypes(t []sqlscan.Token, i int) string {
	if i >= len(t) || t[i].Kind != sqlscan.Punct || t[i].Text != "(" {
		return ""
	}
	var out []string
	last, depth, inDefault := "", 0, false
	for ; i < len(t); i++ {
		k := t[i]
		switch {
		case k.Kind == sqlscan.Punct && k.Text == "(":
			depth++
		case k.Kind == sqlscan.Punct && k.Text == ")":
			if depth--; depth == 0 {
				if last != "" {
					out = append(out, last)
				}
				return strings.Join(out, ",")
			}
		case k.Kind == sqlscan.Punct && k.Text == "," && depth == 1:
			out = append(out, last)
			last, inDefault = "", false
		case depth == 1 && k.Kind == sqlscan.Punct && k.Text == "[" && !inDefault:
			last += "[]"
		case depth == 1 && k.Kind == sqlscan.Word && k.Is("default"):
			inDefault = true
		case depth == 1 && k.Kind == sqlscan.Word && !inDefault:
			last = typeAlias[k.Text]
			if last == "" {
				last = k.Text
			}
		}
	}
	return ""
}

// badSetConfig checks one set_config call (t starts after the name): set_config('<allowed GUC>', <value>, true). The third argument must be the
// literal true (transaction-local); a session-wide false would outlive the transaction on a pooled connection.
func badSetConfig(t []sqlscan.Token) string {
	if len(t) == 0 || t[0].Kind != sqlscan.Punct || t[0].Text != "(" {
		return "set_config is not called directly"
	}
	var args [][]sqlscan.Token
	cur, depth := []sqlscan.Token(nil), 0
	for _, k := range t {
		switch {
		case k.Kind == sqlscan.Punct && k.Text == "(":
			if depth++; depth == 1 {
				continue
			}
		case k.Kind == sqlscan.Punct && k.Text == ")":
			if depth--; depth == 0 {
				args = append(args, cur)
				cur = nil
			}
		case k.Kind == sqlscan.Punct && k.Text == "," && depth == 1:
			args, cur = append(args, cur), nil
			continue
		}
		if depth > 0 {
			cur = append(cur, k)
		}
		if depth == 0 {
			break
		}
	}
	if len(args) != 3 {
		return "set_config must have exactly three arguments"
	}
	if len(args[0]) != 1 || args[0][0].Kind != sqlscan.String || !inList(setContextGUCs, args[0][0].Text) {
		return "set_config may only set the app.* context GUCs of app.set_context, by literal name"
	}
	if len(args[2]) != 1 || !args[2][0].Is("true") {
		return "set_config must be transaction-local (third argument the literal true)"
	}
	return ""
}

// definedFuncs lists the function and procedure names a statement creates (last name segment).
func definedFuncs(t []sqlscan.Token, out map[string]bool) {
	for i := 1; i+1 < len(t); i++ {
		if (t[i].Is("function") || t[i].Is("procedure")) && t[0].Is("create") {
			n, _ := qname(t, i+1)
			out[n[strings.LastIndex(n, ".")+1:]] = true
			return
		}
	}
}
