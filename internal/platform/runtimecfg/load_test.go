package runtimecfg

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

func vmBase(t *testing.T) string {
	t.Helper()
	return string(mustRead(t, "../../../deploy/examples/draqen.vm.yaml"))
}

func loadStr(env []string, doc string) (*Result, error) {
	return Load(Options{Path: "mem.yaml", Environ: env, ReadFile: func(string) ([]byte, error) { return []byte(doc), nil }})
}

func problems(err error) map[string]bool {
	out := map[string]bool{}
	var e *Error
	if errors.As(err, &e) {
		for _, p := range e.Problems {
			out[p.Code+"@"+p.Path] = true
		}
	}
	return out
}

type invalidCase struct {
	name string
	edit func(string) string
	want []string
}

func runInvalid(t *testing.T, cases []invalidCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := loadStr(nil, c.edit(vmBase(t)))
			if err == nil {
				t.Fatalf("accepted: %+v", res)
			}
			if ExitCode(err) != ExitConfig || ExitConfig != 78 {
				t.Fatalf("exit code %d", ExitCode(err))
			}
			got := problems(err)
			for _, w := range c.want {
				if !got[w] {
					t.Errorf("missing %s in %v", w, err)
				}
			}
			for _, bad := range []string{"hunter2", "u:p@"} {
				if strings.Contains(err.Error(), bad) {
					t.Errorf("error repeats a secret value: %v", err)
				}
			}
		})
	}
}

func TestSizeAndDepthLimits(t *testing.T) {
	big := "version: 1\n# " + strings.Repeat("x", MaxBytes) + "\n"
	if _, err := loadStr(nil, big); !problems(err)[CodeTooLarge+"@"] {
		t.Errorf("size limit: %v", err)
	}
	deep := "version: 1\nedge: " + strings.Repeat("[", 40) + strings.Repeat("]", 40) + "\n"
	if _, err := loadStr(nil, deep); !strings.Contains(fmt.Sprint(err), CodeTooDeep) {
		t.Errorf("deep nesting: %v", err)
	}
	many := "version: 1\nedge:\n  trusted_proxies: [" + strings.Repeat("10.0.0.0/8,", 5000) + "10.0.0.0/8]\n"
	if _, err := loadStr(nil, many); !strings.Contains(fmt.Sprint(err), CodeTooLarge) {
		t.Errorf("node count: %v", err)
	}
}

func TestWarningsDoNotFail(t *testing.T) {
	doc := strings.Replace(vmBase(t), "ssl_mode: verify-full", "ssl_mode: disable", 1)
	res, err := loadStr(nil, doc)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, w := range res.Warnings {
		got[w.Code] = true
		if w.Fix == "" {
			t.Errorf("warning %s has no fix hint", w.Code)
		}
	}
	if !got[CodeWarnLocalKey] || !got[CodeWarnInsecure] {
		t.Errorf("warnings: %v", res.Warnings)
	}
}

func TestMissingFileRules(t *testing.T) {
	missing := func(string) ([]byte, error) { return nil, os.ErrNotExist }
	// default path missing: environment only (Lambda)
	_, err := Load(Options{ReadFile: missing, Environ: nil})
	if !problems(err)[CodeRequired+"@profile"] {
		t.Errorf("env-only without profile: %v", err)
	}
	// explicit DRAQEN_CONFIG missing: error
	_, err = Load(Options{ReadFile: missing, Environ: []string{"DRAQEN_CONFIG=/nope.yaml"}})
	if !problems(err)[CodeFile+"@"] {
		t.Errorf("explicit missing: %v", err)
	}
	if ExitCode(errors.New("other")) != 1 || ExitCode(nil) != 0 {
		t.Error("ExitCode")
	}
}

func rep(old, repl string) func(string) string {
	return func(s string) string { return strings.Replace(s, old, repl, 1) }
}

func add(extra string) func(string) string { return func(s string) string { return s + extra } }
