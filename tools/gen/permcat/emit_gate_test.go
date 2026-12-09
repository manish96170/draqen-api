package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func withGates(t *testing.T, m map[string]conditionalGate) {
	t.Helper()
	conditionalGates = m
	t.Cleanup(func() { conditionalGates = nil })
}

func TestGateLiteral(t *testing.T) {
	withGates(t, map[string]conditionalGate{"a.b": {Setting: "s.k", OwnerAlways: true}, "c.d": {Setting: "s.j"}})
	for id, want := range map[string]string{
		"a.b": `, Conditional: authz.ConditionalGate{Setting: "s.k", OwnerAlways: true}`,
		"c.d": `, Conditional: authz.ConditionalGate{Setting: "s.j", OwnerAlways: false}`,
		"x.y": "",
	} {
		if got := gateLiteral(id); got != want {
			t.Errorf("%s: %q", id, got)
		}
	}
	if defaultConditional["security.level.override"] != (conditionalGate{Setting: "security.admins_see_all", OwnerAlways: true}) || len(defaultConditional) != 1 {
		t.Fatalf("the reviewed default changed: %+v", defaultConditional)
	}
}

func TestConditionalGateEmittedAndValidated(t *testing.T) {
	withGates(t, map[string]conditionalGate{"access.request.create": {Setting: "s.k", OwnerAlways: true}})
	dir, err := genDir(t, "testdata")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, catalogFile))
	if n := strings.Count(string(got), "Conditional:"); n != 1 || !strings.Contains(string(got), `{ID: "access.request.create"`) ||
		!strings.Contains(string(got), `Conditional: authz.ConditionalGate{Setting: "s.k", OwnerAlways: true}}`) {
		t.Fatalf("want exactly one gate on access.request.create (%d)", n)
	}
	for name, tc := range map[string]struct {
		m    map[string]conditionalGate
		part string
	}{
		"missing atom": {map[string]conditionalGate{"no.such.atom": {Setting: "s.k"}}, "no.such.atom"},
		"no setting":   {map[string]conditionalGate{"access.request.create": {}}, "has no setting"},
		"both gates":   {map[string]conditionalGate{"rule.manage.team": {Setting: "s.k"}}, "both a setting_gate and a conditional gate"},
	} {
		conditionalGates = tc.m
		if _, err := genDir(t, "testdata"); err == nil || !strings.Contains(err.Error(), tc.part) {
			t.Errorf("%s accepted: %v", name, err)
		}
	}
}
