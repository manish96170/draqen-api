package richtext

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func ops(t *testing.T, a, b Doc) string {
	t.Helper()
	d, err := Diff(a, b)
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	for _, o := range d.Blocks {
		s = append(s, fmt.Sprintf("%s:%d:%d", o.Op, o.AIndex, o.BIndex))
	}
	return strings.Join(s, " ")
}

func ps(words ...string) Doc {
	var b []string
	for _, w := range words {
		b = append(b, para(txt(w)))
	}
	return kbDoc(b...)
}

func TestDiffCases(t *testing.T) {
	cases := []struct {
		name string
		a, b Doc
		want string
	}{
		{"same", ps("a", "b"), ps("a", "b"), "equal:0:0 equal:1:1"},
		{"insert end", ps("a"), ps("a", "b"), "equal:0:0 insert:-1:1"},
		{"delete start", ps("a", "b"), ps("b"), "delete:0:-1 equal:1:0"},
		{"replace", ps("a", "b", "c"), ps("a", "x", "c"), "equal:0:0 replace:1:1 equal:2:2"},
		{"replace plus insert", ps("a"), ps("x", "y"), "replace:0:0 insert:-1:1"},
		{"move shows delete insert", ps("a", "b"), ps("b", "a"), "delete:0:-1 equal:1:0 insert:-1:1"},
		{"empty to some", Doc{Schema: 1}, ps("a"), "insert:-1:0"},
		{"both empty", Doc{Schema: 1}, Doc{Schema: 1}, ""},
		{"attrs count", kbDoc(hd("1", "T")), kbDoc(hd("2", "T")), "replace:0:0"},
		{"mention attrs", kbDoc(para(`{"type":"mention","attrs":{"user_id":"` + u1 + `"}}`)), kbDoc(para(`{"type":"mention","attrs":{"user_id":"` + u2 + `"}}`)), "replace:0:0"},
		{"marks", kbDoc(para(`{"type":"text","text":"a","marks":[{"type":"bold"}]}`)), ps("a"), "replace:0:0"},
		{"duplicates", ps("a", "a", "a"), ps("a", "a"), "equal:0:0 equal:1:1 delete:2:-1"},
	}
	for _, c := range cases {
		if got := ops(t, c.a, c.b); got != c.want {
			t.Errorf("%s: %q want %q", c.name, got, c.want)
		}
	}
}

func TestDiffStatsAndApply(t *testing.T) {
	a, b := ps("a", "b", "c", "d"), ps("a", "x", "d", "e", "f")
	d, err := Diff(a, b)
	if err != nil {
		t.Fatal(err)
	}
	if d.Stats != (DiffStats{Added: 2, Removed: 1, Changed: 1}) {
		t.Fatalf("%+v", d.Stats)
	}
	var rebuilt []string
	for _, o := range d.Blocks {
		if o.Op != "delete" {
			rebuilt = append(rebuilt, string(o.NodeB))
		}
	}
	want, _ := diffBlocks(b)
	for i, w := range want {
		if rebuilt[i] != string(w.json) {
			t.Fatalf("block %d differs", i)
		}
	}
	if _, err := json.Marshal(d); err != nil {
		t.Fatal(err)
	}
}

func TestDiffDeterministic(t *testing.T) {
	m := `{"type":"image","attrs":{"width":10,"alt":"x","file_id":"` + u1 + `"}}`
	a, b := kbDoc(m, para(txt("a"))), kbDoc(m, para(txt("b")))
	first, _ := json.Marshal(mustDiff(t, a, b))
	for i := 0; i < 20; i++ {
		if again, _ := json.Marshal(mustDiff(t, a, b)); string(again) != string(first) {
			t.Fatal("not deterministic")
		}
	}
}

func mustDiff(t *testing.T, a, b Doc) BlockDiff {
	t.Helper()
	d, err := Diff(a, b)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func manyBlocks(n int, prefix string) Doc {
	b := make([]string, n)
	for i := range b {
		b[i] = para(txt(fmt.Sprintf("%s%d", prefix, i)))
	}
	return kbDoc(b...)
}

func TestDiffBounds(t *testing.T) {
	if _, err := Diff(manyBlocks(5001, "a"), manyBlocks(1, "a")); err != ErrDiffTooLarge {
		t.Fatalf("5001 blocks: %v", err)
	}
	if d, err := Diff(manyBlocks(5000, "a"), manyBlocks(5000, "a")); err != nil || d.Stats != (DiffStats{}) {
		t.Fatalf("identical 5000 blocks must be cheap: %v", err)
	}
	if _, err := Diff(manyBlocks(3000, "a"), manyBlocks(3000, "b")); err != ErrDiffTooLarge {
		t.Fatalf("quadratic guard: %v", err)
	}
	if d, err := Diff(manyBlocks(1500, "a"), manyBlocks(1500, "b")); err != nil || d.Stats.Changed != 1500 {
		t.Fatalf("within budget: %v", err)
	}
}

func FuzzDiff(f *testing.F) {
	f.Add("a,b,c", "a,x,c")
	f.Add("", "a")
	f.Add("a,a,a", "a")
	f.Fuzz(func(t *testing.T, x, y string) {
		d, err := Diff(ps(strings.Split(x, ",")...), ps(strings.Split(y, ",")...))
		if err != nil {
			return
		}
		a, b := 0, 0
		for _, o := range d.Blocks {
			if o.Op != "insert" {
				a++
			}
			if o.Op != "delete" {
				b++
			}
		}
		na, _ := diffBlocks(ps(strings.Split(x, ",")...))
		nb, _ := diffBlocks(ps(strings.Split(y, ",")...))
		if a != len(na) || b != len(nb) {
			t.Fatalf("rows do not cover input: %d/%d %d/%d", a, len(na), b, len(nb))
		}
	})
}
