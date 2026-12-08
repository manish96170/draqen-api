package main

import (
	"github.com/manish96170/draqen-api/internal/platform/syncid"
)

var epochCols = map[string]bool{"authz_version": true, "roles_epoch": true, "authz_epoch": true}

var benignVerbs = map[string]bool{"select": true, "with": true, "values": true, "table": true, "show": true, "begin": true, "commit": true,
	"rollback": true, "savepoint": true, "release": true, "set": true, "reset": true}

var fromEnd = map[string]bool{"where": true, "join": true, "left": true, "right": true, "inner": true, "outer": true, "cross": true, "full": true,
	"natural": true, "group": true, "order": true, "limit": true, "for": true, "on": true, "union": true, "intersect": true, "except": true,
	"returning": true, "having": true, "window": true, "offset": true, "fetch": true, "using": true, "set": true}

// sqlInfo is what one constant SQL text can do: the lock-order classes it reaches in text order, and whether a statement could not be
// classified (an unknown verb such as LOCK, CALL, DO or EXECUTE can take any lock).
type sqlInfo struct {
	classes []syncid.Class
	unknown bool
}

// classify tokenizes sql and returns what its statements reach; a statement that only reads is ClassNone.
func classify(sql string) sqlInfo {
	var info sqlInfo
	var cur []tok
	flush := func() {
		if len(cur) > 0 {
			info.stmt(cur)
		}
		cur = nil
	}
	for _, t := range lex(sql) {
		if t.k == 'p' && t.s == ";" {
			flush()
			continue
		}
		cur = append(cur, t)
	}
	flush()
	return info
}

func word(ts []tok, i int) string {
	if i >= 0 && i < len(ts) && ts[i].k == 'w' {
		return ts[i].s
	}
	return ""
}

// nameAt reads an optionally qualified name starting at i and returns its last part and the index after it.
func nameAt(ts []tok, i int) (string, int) {
	for i < len(ts) && ts[i].k == 'w' && (ts[i].s == "only" || ts[i].s == "table") {
		i++
	}
	if i >= len(ts) || ts[i].k == 'p' || ts[i].k == 'l' {
		return "", i
	}
	n := ts[i].s
	for i+2 < len(ts) && ts[i+1].s == "." && ts[i+1].k == 'p' && (ts[i+2].k == 'w' || ts[i+2].k == 'q') {
		n, i = ts[i+2].s, i+2
	}
	return n, i + 1
}

func (in *sqlInfo) stmt(ts []tok) {
	if v := word(ts, 0); !benignVerbs[v] && v != "insert" && v != "update" && v != "delete" && v != "merge" && v != "truncate" && v != "explain" {
		in.unknown = true
		return
	}
	var from []string
	lock, wrote, epoch, inSet := false, false, false, false
	for i := 0; i < len(ts); i++ {
		w, prev := word(ts, i), word(ts, i-1)
		switch {
		case w == "insert" && word(ts, i+1) == "into", w == "merge" && word(ts, i+1) == "into":
			n, _ := nameAt(ts, i+2)
			in.classes, wrote = append(in.classes, tableClass(n, w == "insert")), true
		case w == "update" && prev != "for" && prev != "do" && prev != "key":
			n, _ := nameAt(ts, i+1)
			in.classes, wrote = append(in.classes, tableClass(n, false)), true
		case w == "delete" && word(ts, i+1) == "from", w == "truncate":
			n, _ := nameAt(ts, i+1+btoi(w == "delete"))
			in.classes, wrote = append(in.classes, tableClass(n, false)), true
		case w == "for" && (word(ts, i+1) == "update" || word(ts, i+1) == "share" || word(ts, i+1) == "no" || word(ts, i+1) == "key"):
			lock = true
		case w == "from" || w == "join" || w == "using":
			from = append(from, fromNames(ts, i+1)...)
		case w == "set":
			inSet = true
		case inSet && (w == "where" || w == "from" || w == "returning"):
			inSet = false
		case inSet && epochCols[w] && i+1 < len(ts) && ts[i+1].s == "=":
			epoch = true
		}
		if c, ok := callClass(ts, i); ok {
			in.classes = append(in.classes, c)
		}
	}
	if lock {
		for _, n := range from {
			in.classes = append(in.classes, tableClass(n, false))
		}
	}
	if epoch {
		kept := in.classes[:0]
		for _, c := range in.classes {
			if c != syncid.ClassDomain {
				kept = append(kept, c)
			}
		}
		in.classes = append(kept, syncid.ClassEpoch)
	}
	if !wrote && !lock && !epoch && len(in.classes) == 0 {
		in.classes = append(in.classes, syncid.ClassNone)
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// fromNames reads the table names of a FROM or JOIN list starting at i (comma-separated, aliases skipped).
func fromNames(ts []tok, i int) (out []string) {
	for n, j := nameAt(ts, i); n != ""; {
		out = append(out, n)
		for ; j < len(ts) && !fromEnd[word(ts, j)] && ts[j].s != ")" && ts[j].s != ","; j++ {
		}
		if j >= len(ts) || ts[j].s != "," {
			break
		}
		n, j = nameAt(ts, j+1)
	}
	return out
}

// callClass recognises audit.write(...), next_sync_id(...) and the limiter functions, qualified or not, quoted or not, with any spacing.
func callClass(ts []tok, i int) (syncid.Class, bool) {
	if ts[i].k == 'p' || ts[i].k == 'l' {
		return 0, false
	}
	if ts[i].s == "audit" && i+2 < len(ts) && ts[i+1].s == "." && ts[i+2].s == "write" {
		return syncid.ClassAudit, true
	}
	if ts[i].s == "next_sync_id" && i+1 < len(ts) && ts[i+1].s == "(" {
		return syncid.ClassSync, true
	}
	if (ts[i].s == "limiter_merge" || ts[i].s == "limiter_add_usage") && i+1 < len(ts) && ts[i+1].s == "(" {
		return syncid.ClassLimiter, true
	}
	return 0, false
}
