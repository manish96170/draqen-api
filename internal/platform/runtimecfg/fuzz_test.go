package runtimecfg

import (
	"os"
	"strings"
	"testing"
)

func FuzzParse(f *testing.F) {
	fs, _ := os.ReadDir("../../../deploy/examples")
	for _, e := range fs {
		if b, err := os.ReadFile("../../../deploy/examples/" + e.Name()); err == nil {
			f.Add(b)
		}
	}
	for _, s := range []string{"", "---\n---\n", "a: &x [*x]\n", "<<: {a: 1}\n", "version: !!binary AA==\n", "version: 1\nprofile: vm\nz: *a\n",
		strings.Repeat("[", 200), "version: 1\ndb: {app_dsn_ref: \"postgres" + "://u:p@h/d\"}\n", "{\"version\":1,\"profile\":\"vm\"}", "version: 1\r\nprofile: vm\r\n"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		res, err := Load(Options{Path: "f.yaml", ReadFile: func(string) ([]byte, error) { return data, nil }})
		again, err2 := Load(Options{Path: "f.yaml", ReadFile: func(string) ([]byte, error) { return data, nil }})
		if (err == nil) != (err2 == nil) {
			t.Fatal("not deterministic")
		}
		if err != nil {
			if ExitCode(err) != ExitConfig || len(err.(*Error).Problems) == 0 { //nolint:errorlint // Load returns *Error directly
				t.Fatalf("bad error %T", err)
			}
			return
		}
		if len(res.Warnings) != len(again.Warnings) {
			t.Fatal("warnings differ")
		}
		if errs, _ := Split(Validate(&res.Config)); len(errs) != 0 {
			t.Fatalf("accepted a config that fails Validate: %v", errs)
		}
		for k := range Compile(&res.Config, "") {
			if Denied(k) {
				t.Fatalf("compiled %s", k)
			}
		}
	})
}
