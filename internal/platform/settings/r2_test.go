package settings

import (
	"strings"
	"testing"
)

// R2 hypothesis 1: an absurd exponent anywhere in a value must be refused, never panic the schema validator or cost memory.
func TestExtremeNumbersInAJSONValueAreRefused(t *testing.T) {
	reg := mustReg(t, `[{"key":"num.nested","category":"c","value_type":"json","json_schema":{"type":"object","properties":{"n":{"type":"number","maximum":1}}},"default_value":{},"scopes":["workspace"]}]`)
	e, _ := newEngine(t, reg, nil)
	def, _ := e.reg.Def("num.nested")
	for _, v := range []string{`{"n":1e1000000000}`, `{"n":1e999999}`, `{"n":-1e1000000000}`, `{"n":[1e400000]}`, `{"n":0.5}`} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s panicked: %v", v, r)
				}
			}()
			err := e.validateValue(def, j(v))
			if v == `{"n":0.5}` && err != nil {
				t.Errorf("an ordinary number is allowed: %v", err)
			}
			if v != `{"n":0.5}` && err == nil {
				t.Errorf("%s must be refused", v)
			}
		}()
	}
}

// R2 U20-06: the documented example in full fails closed with a message that names the key and the missing definition; without that one key it loads.
func TestDocumentedExampleFailsExplicitlyOnShellLayout(t *testing.T) {
	_, err := Load(fsOf(map[string]string{"example.json": ex0(t), "shell.json": deferred0(t)}))
	if err == nil || !strings.Contains(err.Error(), "shell.layout") || !strings.Contains(err.Error(), "#/defs/shell_layout_v1") {
		t.Fatalf("the failure must name the key and the unresolved reference: %v", err)
	}
	if _, err := Load(fsOf(map[string]string{"example.json": ex0(t)})); err != nil {
		t.Fatalf("the example without the deferred key loads: %v", err)
	}
}

func TestOlderSnapshotIsNeverShared(t *testing.T) {
	e, q, ctx, _ := cacheRig(t, nil)
	q.iso = "repeatable read"
	for range 2 {
		if _, err := e.Resolve(ctx, q, wsA, "comments.allow_threads", Context{}); err != nil {
			t.Fatal(err)
		}
	}
	if q.count() != 2 {
		t.Fatalf("a repeatable-read load must not be cached, queries=%d", q.count())
	}
	q.iso = ""
	for range 2 {
		_, _ = e.Resolve(ctx, q, wsA, "comments.allow_threads", Context{})
	}
	if q.count() != 3 {
		t.Fatalf("read committed loads are cached again, queries=%d", q.count())
	}
}

func TestCapBoundsAreBounded(t *testing.T) {
	for _, c := range []string{`{"max":1e999999}`, `{"max":1e401}`, `{"min":-1e1000000000}`} {
		if _, err := parseCap(j(c)); err == nil {
			t.Errorf("%s must be refused", c)
		}
	}
	if _, err := parseCap(j(`{"max":1e3}`)); err != nil {
		t.Fatal(err)
	}
}
