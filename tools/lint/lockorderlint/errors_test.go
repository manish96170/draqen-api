package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestEveryTypeErrorIsReturned(t *testing.T) {
	_, err := analyse("testdata/twoerrors")
	if err == nil {
		t.Fatal("two type errors analysed without an error")
	}
	for _, want := range []string{"a.go", "a2.go", "b.go", "3 errors kept, 2 packages loaded"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
}

func TestCleanFixtureAnalyses(t *testing.T) {
	if _, err := analyse("testdata/clean"); err != nil {
		t.Fatal(err)
	}
}

func TestCLIExitsTwoWithTheFullList(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "lockorderlint")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	out, err := exec.Command(bin, "-root", "testdata/twoerrors").CombinedOutput()
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 2 {
		t.Fatalf("want exit 2, got %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "a.go") || !strings.Contains(string(out), "b.go") {
		t.Errorf("list incomplete:\n%s", out)
	}
	if err := exec.Command(bin, "-root", "testdata/clean").Run(); err != nil {
		t.Errorf("clean fixture: %v", err)
	}
	_ = os.Stdout
}

func TestEveryBuildConfigurationIsReported(t *testing.T) {
	_, err := analyse("testdata/tagged")
	if err == nil {
		t.Fatal("type errors in two configurations analysed without an error")
	}
	for _, want := range []string{"missingDefault", "missingRed", "[default]", "[red]"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
}

func TestLaterLoadFailureKeepsEarlierConfigurationErrors(t *testing.T) {
	_, err := analyse("testdata/mixed")
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"[default]", "missingDefault", "nonexistent"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
}
