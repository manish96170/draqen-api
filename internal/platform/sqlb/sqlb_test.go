package sqlb

import (
	"fmt"
	"math/rand"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

type leaf struct{ vals []any }

func (l leaf) Write(b *Builder) string {
	if len(l.vals) == 0 {
		return ""
	}
	ps := make([]string, len(l.vals))
	for i, v := range l.vals {
		ps[i] = "c = " + b.Arg(v)
	}
	return strings.Join(ps, " OR ")
}

var ph = regexp.MustCompile(`\$(\d+)`)

func gen(r *rand.Rand, depth int, next *int) (Fragment, []any) {
	if depth == 0 || r.Intn(3) == 0 {
		var vs []any
		for i := r.Intn(4); i > 0; i-- {
			vs = append(vs, *next)
			*next++
		}
		return leaf{vs}, vs
	}
	var kids []Fragment
	var all []any
	for i := r.Intn(5); i > 0; i-- {
		f, v := gen(r, depth-1, next)
		kids = append(kids, f)
		all = append(all, v...)
	}
	return And(kids...), all
}

func TestBindNestedProperty(t *testing.T) {
	for seed := int64(0); seed < 500; seed++ {
		r := rand.New(rand.NewSource(seed))
		n := 0
		f, want := gen(r, 4, &n)
		start := 1 + r.Intn(7)
		sql, args := Bind(f, start)
		if fmt.Sprint(args) != fmt.Sprint(want) {
			t.Fatalf("seed %d args %v want %v", seed, args, want)
		}
		ms := ph.FindAllStringSubmatch(sql, -1)
		if len(ms) != len(want) {
			t.Fatalf("seed %d: %d placeholders for %d args", seed, len(ms), len(want))
		}
		for i, m := range ms {
			if got, _ := strconv.Atoi(m[1]); got != start+i {
				t.Fatalf("seed %d: placeholder %d is $%s, want $%d in %q", seed, i, m[1], start+i, sql)
			}
		}
	}
}

func TestAndSkipsEmptyAndWraps(t *testing.T) {
	sql, args := Bind(And(leaf{}, And(), nil, leaf{[]any{"a"}}, And(leaf{[]any{"b", "c"}}, leaf{})), 3)
	if want := "(c = $3) AND ((c = $4 OR c = $5))"; sql != want {
		t.Fatalf("got %q want %q", sql, want)
	}
	if fmt.Sprint(args) != "[a b c]" {
		t.Fatalf("args %v", args)
	}
	if s, a := Bind(And(leaf{}, And()), 1); s != "" || len(a) != 0 {
		t.Fatalf("all-empty must be TRUE (empty): %q %v", s, a)
	}
}

func TestBuilderArgs(t *testing.T) {
	var b Builder
	if b.Arg(1) != "$1" || b.Arg("x") != "$2" || len(b.Args()) != 2 {
		t.Fatal("builder numbering")
	}
}
