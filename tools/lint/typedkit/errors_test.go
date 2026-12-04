package typedkit

import (
	"strings"
	"testing"
)

func loadFixture(t *testing.T, name string) error {
	t.Helper()
	_, err := Load("testdata/"+name, func(rel string) bool { return strings.HasPrefix(rel, "internal/") })
	return err
}

func TestEveryTypeErrorIsReturned(t *testing.T) {
	err := loadFixture(t, "twoerrors")
	if err == nil {
		t.Fatal("two type errors loaded without an error")
	}
	for _, want := range []string{"a.go", "b.go", "2 errors kept, 2 packages loaded"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
}

func TestNoTruncation(t *testing.T) {
	err := loadFixture(t, "manyerrors")
	if err == nil || strings.Contains(err.Error(), "more") || strings.Count(err.Error(), "a.go") != 14 {
		t.Fatalf("want all 14 errors listed, got:\n%v", err)
	}
	if !strings.Contains(err.Error(), "14 errors kept, 1 packages loaded") {
		t.Errorf("accounting missing:\n%v", err)
	}
}

func TestCleanFixtureLoads(t *testing.T) {
	if err := loadFixture(t, "clean"); err != nil {
		t.Fatal(err)
	}
}

func TestExportFailureKeepsGeneratedDiagnostic(t *testing.T) {
	t.Setenv("GOFLAGS", "-nosuchflag")
	err := loadFixture(t, "geninfault")
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"run make gen-platform", "nosuchflag"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
}
