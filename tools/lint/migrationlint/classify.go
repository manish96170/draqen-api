package main

import (
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// Info is the classification of one statement. A statement the classifier does not know is refused (fail closed).
type Info struct {
	Kind         string // create_table create_index create_policy create_other alter_table alter_other drop truncate lock comment grant revoke dml set role txn analyze
	Table        string // normalized target table for table, index and policy statements
	Concurrently bool
	IfNotExists  bool   // CREATE TABLE IF NOT EXISTS: the table may already exist and hold rows
	Obj          string // object word of CREATE and ALTER (function, procedure, trigger, ...)
}

var createObjects = map[string]bool{"schema": true, "extension": true, "type": true, "view": true, "function": true, "procedure": true, "trigger": true, "sequence": true, "domain": true}
var createMods = map[string]bool{"or": true, "replace": true, "unique": true, "temp": true, "temporary": true, "unlogged": true, "global": true, "local": true, "recursive": true, "materialized": true, "constraint": true}
var alterOther = map[string]bool{"policy": true, "sequence": true, "type": true, "index": true, "view": true, "function": true, "procedure": true, "schema": true, "extension": true, "domain": true}
var txnWords = map[string]bool{"begin": true, "commit": true, "rollback": true, "start": true, "savepoint": true, "release": true, "end": true, "abort": true, "prepare": true}

func word(t []sqlscan.Token, i int) string {
	if i < len(t) && t[i].Kind == sqlscan.Word {
		return t[i].Text
	}
	return ""
}

// qname reads [schema.]name at i and returns it normalized (lower case unquoted, exact quoted, public. dropped) and the next index.
func qname(t []sqlscan.Token, i int) (string, int) {
	name := ""
	for i < len(t) && (t[i].Kind == sqlscan.Word || t[i].Kind == sqlscan.Ident) {
		name += t[i].Text
		i++
		if i+1 < len(t) && t[i].Text == "." && t[i].Kind == sqlscan.Punct && (t[i+1].Kind == sqlscan.Word || t[i+1].Kind == sqlscan.Ident) {
			name += "."
			i++
			continue
		}
		break
	}
	return strings.TrimPrefix(name, "public."), i
}

func skipWords(t []sqlscan.Token, i int, ws ...string) int {
	for i < len(t) {
		ok := false
		for _, w := range ws {
			ok = ok || word(t, i) == w
		}
		if !ok {
			break
		}
		i++
	}
	return i
}

func classify(st sqlscan.Stmt) (Info, bool) {
	t := st.Toks
	switch w := word(t, 0); {
	case w == "create":
		return classifyCreate(t)
	case w == "alter":
		return classifyAlter(t)
	case w == "set":
		i := skipWords(t, 1, "local", "session")
		switch word(t, i) {
		case "lock_timeout", "statement_timeout":
			return Info{Kind: "set"}, true
		case "role", "authorization":
			return Info{Kind: "role"}, true
		}
		return Info{}, false
	case w == "reset" && word(t, 1) == "role" && len(t) == 2:
		return Info{Kind: "role"}, true
	case w == "drop" || w == "truncate" || w == "lock" || w == "comment" || w == "grant" || w == "revoke" || w == "analyze":
		return Info{Kind: w}, true
	case w == "insert" || w == "update" || w == "delete" || w == "with":
		return Info{Kind: "dml"}, true
	case w == "select":
		for _, k := range t {
			if k.Is("into") {
				return Info{}, false
			}
		}
		return Info{Kind: "dml"}, true
	case txnWords[w]:
		return Info{Kind: "txn"}, true
	}
	return Info{}, false
}

func classifyCreate(t []sqlscan.Token) (Info, bool) {
	i := skipWords(t, 1, "or", "replace", "unique", "temp", "temporary", "unlogged", "global", "local", "recursive", "materialized", "constraint")
	switch obj := word(t, i); {
	case obj == "table":
		n, _ := qname(t, skipWords(t, i+1, "if", "not", "exists"))
		return Info{Kind: "create_table", Table: n, IfNotExists: word(t, i+1) == "if"}, true
	case obj == "index":
		info := Info{Kind: "create_index", Concurrently: word(t, i+1) == "concurrently"}
		for j := i; j < len(t); j++ {
			if t[j].Is("on") {
				info.Table, _ = qname(t, skipWords(t, j+1, "only"))
				break
			}
		}
		return info, true
	case obj == "policy":
		_, j := qname(t, i+1)
		if word(t, j) != "on" {
			return Info{}, false
		}
		n, _ := qname(t, j+1)
		return Info{Kind: "create_policy", Table: n}, true
	case obj == "role" || obj == "user" || obj == "group":
		return Info{Kind: "role"}, true
	case createObjects[obj]:
		return Info{Kind: "create_other", Obj: obj}, true
	}
	return Info{}, false
}

func classifyAlter(t []sqlscan.Token) (Info, bool) {
	switch obj := word(t, 1); {
	case obj == "table":
		n, _ := qname(t, skipWords(t, 2, "if", "exists", "only"))
		return Info{Kind: "alter_table", Table: n}, true
	case obj == "role" || obj == "user" || obj == "group":
		return Info{Kind: "role"}, true
	case alterOther[obj]:
		return Info{Kind: "alter_other", Obj: obj}, true
	}
	return Info{}, false
}

// seq reports whether the words appear one after another anywhere in t (comments never interrupt: they are not tokens).
func seq(t []sqlscan.Token, words ...string) bool {
	for i := 0; i+len(words) <= len(t); i++ {
		ok := true
		for j, w := range words {
			ok = ok && t[i+j].Is(w)
		}
		if ok {
			return true
		}
	}
	return false
}

func hasWord(t []sqlscan.Token, words ...string) bool {
	for _, k := range t {
		for _, w := range words {
			if k.Is(w) {
				return true
			}
		}
	}
	return false
}
