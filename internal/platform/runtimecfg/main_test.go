package runtimecfg

import (
	"os"
	"path/filepath"
	"testing"
)

func exampleFiles(t *testing.T) []string {
	t.Helper()
	fs, err := filepath.Glob("../../../deploy/examples/draqen.*.yaml")
	if err != nil || len(fs) != 4 {
		t.Fatalf("examples: %v %v", fs, err)
	}
	return fs
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestExamplesValidate(t *testing.T) {
	for _, f := range exampleFiles(t) {
		res, err := Load(Options{Path: f})
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if res.Config.Version != 1 {
			t.Errorf("%s: version", f)
		}
	}
}
