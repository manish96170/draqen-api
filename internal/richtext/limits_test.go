package richtext

import (
	"runtime"
	"strings"
	"testing"
)

// quote chain: doc is depth 1, every nested node adds one, the text leaf counts.
func quoteChain(k int) []byte {
	inner := `{"type":"paragraph","content":[` + txt("x") + `]}`
	for i := 0; i < k; i++ {
		inner = `{"type":"blockquote","content":[` + inner + `]}`
	}
	return env(docOf(inner))
}

func TestDepthLimit(t *testing.T) {
	if _, err := run(t, ProfileDocument, quoteChain(17)); err != nil { // depth 20
		t.Fatalf("depth 20 rejected: %v", err)
	}
	_, err := run(t, ProfileDocument, quoteChain(18)) // depth 21
	wantErr(t, err, "richtext_too_deep", "")
	_, err = run(t, ProfileDocument, quoteChain(25))
	wantErr(t, err, "richtext_too_deep", "")
}

func allocated(f func()) uint64 {
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	f()
	runtime.ReadMemStats(&b)
	return b.TotalAlloc - a.TotalAlloc
}

func TestDepthBombsAreBoundedInMemory(t *testing.T) {
	arrays := []byte(`{"schema":1,"doc":` + nested("[", "", "]", 400000) + `}`)
	objects := []byte(`{"schema":1,"doc":` + nested(`{"a":`, "1", "}", 200000) + `}`)
	nodes := []byte(`{"schema":1,"doc":` + nested(`{"type":"blockquote","content":[`, "{}", "]}", 20000) + `}`)
	for name, in := range map[string][]byte{"arrays": arrays, "objects": objects, "nodes": nodes} {
		var err error
		n := allocated(func() { _, err = run(t, ProfileDocument, in) })
		wantErr(t, err, "richtext_too_deep", "")
		if n > 16<<20 {
			t.Errorf("%s bomb allocated %d bytes", name, n)
		}
	}
}

func TestNodeLimit(t *testing.T) {
	body := func(paras int, extra string) []byte {
		return env(docOf(strings.Repeat(para(txt("a"))+",", paras) + extra))
	}
	hr := `{"type":"horizontalRule"}`
	if _, err := run(t, ProfileDocument, body(9999, hr)); err != nil { // 1 + 2*9999 + 1 = 20000
		t.Fatalf("20000 nodes rejected: %v", err)
	}
	_, err := run(t, ProfileDocument, body(9999, hr+","+hr))
	wantErr(t, err, "richtext_too_large", "")
	_, err = run(t, ProfileDocument, body(10000, hr))
	wantErr(t, err, "richtext_too_large", "")
}

func TestTextLimit(t *testing.T) {
	big := func(n int) []byte { return env(docOf(para(txt(strings.Repeat("a", n))))) }
	d, err := run(t, ProfileDocument, big(1<<20))
	if err != nil || len(d.Text) != 1<<20 {
		t.Fatalf("1 MiB text rejected: %v", err)
	}
	_, err = run(t, ProfileDocument, big(1<<20+1))
	wantErr(t, err, "richtext_too_large", "")
}

func TestJSONLimit(t *testing.T) {
	base := string(env(docOf(para(txt("a")))))
	pad := func(n int) []byte { return []byte(base + strings.Repeat(" ", n-len(base))) }
	if _, err := run(t, ProfileDocument, pad(2<<20)); err != nil {
		t.Fatalf("2 MiB input rejected: %v", err)
	}
	_, err := run(t, ProfileDocument, pad(2<<20+1))
	wantErr(t, err, "richtext_too_large", "")
	n := len(base)
	_, err = Normalize(pad(n+1), Options{Profile: ProfileDocument, MaxBytes: n})
	wantErr(t, err, "richtext_too_large", "")
	if _, err = Normalize(pad(n), Options{Profile: ProfileDocument, MaxBytes: n}); err != nil {
		t.Fatalf("input at MaxBytes rejected: %v", err)
	}
}

func TestTableLimits(t *testing.T) {
	cell := `{"type":"tableCell","content":[` + para(txt("c")) + `]}`
	table := func(rows, cols int) []byte {
		row := `{"type":"tableRow","content":[` + strings.TrimSuffix(strings.Repeat(cell+",", cols), ",") + `]}`
		return env(docOf(`{"type":"table","content":[` + strings.TrimSuffix(strings.Repeat(row+",", rows), ",") + `]}`))
	}
	if _, err := run(t, ProfileDocument, table(50, 20)); err != nil {
		t.Fatalf("50x20 rejected: %v", err)
	}
	_, err := run(t, ProfileDocument, table(51, 1))
	wantErr(t, err, "richtext_too_large", "")
	_, err = run(t, ProfileDocument, table(1, 21))
	wantErr(t, err, "richtext_too_large", "")
}
