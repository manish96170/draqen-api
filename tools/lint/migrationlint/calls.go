package main

import (
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// safeCalls are the functions a migration statement may call without having defined them. Anything else that looks like
// a call (name followed by a parenthesis) in DML or an index expression is refused: a call can run arbitrary code.
var safeCalls = strings.Fields(`coalesce nullif greatest least count sum min max avg now lower upper concat length trim btrim substr
substring replace jsonb_build_object jsonb_build_array to_jsonb jsonb_agg array_agg string_agg gen_random_uuid uuid_generate_v4
md5 to_tsvector date_trunc extract abs round unnest generate_series current_setting nextval`)

// callKeywords may precede a parenthesis without being a function call.
var callKeywords = strings.Fields(`values in exists any all some as on conflict over by and or not set where when then else case
between like ilike select distinct returning using from join union intersect except limit offset having filter within group
order is null array row key do constraint unique primary check references lateral with partition cast interval timestamp
timestamptz numeric varchar char text uuid int integer bigint smallint boolean date time`)

// bodyBanned are words that may not appear in a function or procedure body: it could run dynamic or destructive SQL.
var bodyBanned = strings.Fields(`execute drop truncate alter grant revoke create lock copy load vacuum cluster reindex refresh`)

func isName(k sqlscan.Token) bool { return k.Kind == sqlscan.Word || k.Kind == sqlscan.Ident }

func inList(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// unknownCall returns the first function call in t whose name is neither safe nor defined in the migration tree.
func unknownCall(t []sqlscan.Token, defined map[string]bool) string {
	for i := 0; i+1 < len(t); i++ {
		if !isName(t[i]) || t[i+1].Kind != sqlscan.Punct || t[i+1].Text != "(" || t[i].Kind == sqlscan.Word && inList(callKeywords, t[i].Text) {
			continue
		}
		j := i
		for j >= 2 && t[j-1].Text == "." && t[j-1].Kind == sqlscan.Punct && isName(t[j-2]) {
			j -= 2
		}
		if j > 0 && (t[j-1].Is("into") || t[j-1].Is("update") || t[j-1].Is("table") || t[j-1].Is("only") || t[j-1].Is("on") || t[j-1].Is("using")) {
			continue
		}
		if n := strings.ToLower(t[i].Text); !inList(safeCalls, n) && !inList(unsafeCalls, n) && !defined[t[i].Text] {
			return t[i].Text
		}
	}
	return ""
}

// bodies returns the SQL text of every dollar-quoted or `AS '...'` body of a function or procedure statement.
func bodies(t []sqlscan.Token) []string {
	var out []string
	for i, k := range t {
		if k.Kind == sqlscan.Dollar || k.Kind == sqlscan.String && i > 0 && t[i-1].Is("as") {
			out = append(out, k.Text)
		}
	}
	return out
}

// badBody reports the first banned word or unsafe call inside the bodies of a function statement; a body that does not
// tokenize is refused too.
func badBody(t []sqlscan.Token) string {
	setCtx := createsSetContext(t)
	for _, b := range bodies(t) {
		res, err := sqlscan.Scan(b)
		if err != nil {
			return "body does not tokenize"
		}
		for _, st := range res.Stmts {
			for _, k := range st.Toks {
				if k.Kind == sqlscan.Word && inList(bodyBanned, k.Text) {
					return "body uses " + strings.ToUpper(k.Text)
				}
				if isName(k) && inList(unsafeCalls, k.Text) && !(setCtx && k.Text == "set_config") {
					return "body calls " + k.Text
				}
			}
		}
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

// createsSetContext reports whether t is CREATE [OR REPLACE] FUNCTION app.set_context: the one function allowed to call set_config
// (F00 U58, data-model/01 3.0.1), because it is the single place that sets the transaction GUCs. Any other body refuses the call.
func createsSetContext(t []sqlscan.Token) bool {
	for i := 1; i+1 < len(t); i++ {
		if t[i].Is("function") && t[0].Is("create") {
			n, _ := qname(t, i+1)
			return n == "app.set_context"
		}
	}
	return false
}
