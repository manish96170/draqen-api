package main

import "strings"

var typeAlias = map[string]string{
	"int": "integer", "int4": "integer", "int8": "bigint", "int2": "smallint", "bool": "boolean", "float8": "double precision",
	"float4": "real", "timestamptz": "timestamp with time zone", "timestamp": "timestamp without time zone", "varchar": "character varying",
	"timetz": "time with time zone", "decimal": "numeric", "bpchar": "character", "char": "character",
}

type param struct{ name, typ string }

func isMultiWord(t tokens) bool {
	a, b := word(t, 0), word(t, 1)
	return a == "double" && b == "precision" || (a == "character" || a == "bit") && b == "varying" ||
		(a == "timestamp" || a == "time") && (b == "with" || b == "without")
}

// typeName normalises a type the way regprocedure prints it (no modifiers, aliases resolved, pg_catalog dropped).
func typeName(t tokens) string {
	var parts []string
	arr := ""
	for i := 0; i < len(t); i++ {
		switch {
		case isPunct(t, i, "("):
			if j := closing(t, i); j > 0 {
				i = j
			}
		case isPunct(t, i, "["):
			arr += "[]"
		case isPunct(t, i, "]"):
		case isPunct(t, i, ".") && len(parts) > 0 && i+1 < len(t):
			parts[len(parts)-1] += "." + t[i+1].Text
			i++
		default:
			parts = append(parts, t[i].Text)
		}
	}
	s := strings.Join(parts, " ")
	s = strings.TrimPrefix(s, "pg_catalog.")
	switch s {
	case "timestamp with time zone", "timestamp without time zone", "time with time zone", "time without time zone":
	default:
		if a, ok := typeAlias[s]; ok {
			s = a
		}
	}
	return s + arr
}

// params reads the parenthesised argument list at open and returns the identity arguments (OUT arguments are not part of it).
func params(t tokens, open int) ([]param, int) {
	end := closing(t, open)
	if end < 0 {
		return nil, -1
	}
	var out []param
	depth, from := 0, open+1
	flush := func(to int) {
		a := t[from:to]
		if len(a) == 0 {
			return
		}
		switch word(a, 0) {
		case "out", "table":
			return
		case "in", "inout", "variadic":
			a = a[1:]
		}
		for i := range a {
			if depth == 0 && (word(a, i) == "default" || isPunct(a, i, "=")) {
				a = a[:i]
				break
			}
		}
		p := param{}
		if len(a) > 1 && !isMultiWord(a) && !isPunct(a, 1, "[") && !isPunct(a, 1, "(") && !isPunct(a, 1, ".") {
			p.name, a = strings.ToLower(a[0].Text), a[1:]
		}
		p.typ = typeName(a)
		out = append(out, p)
	}
	for i := open + 1; i < end; i++ {
		switch {
		case isPunct(t, i, "(") || isPunct(t, i, "["):
			depth++
		case isPunct(t, i, ")") || isPunct(t, i, "]"):
			depth--
		case isPunct(t, i, ",") && depth == 0:
			flush(i)
			from = i + 1
		}
	}
	flush(end)
	return out, end + 1
}

func signature(name string, ps []param) string {
	ts := make([]string, len(ps))
	for i, p := range ps {
		ts[i] = p.typ
	}
	return name + "(" + strings.Join(ts, ",") + ")"
}
