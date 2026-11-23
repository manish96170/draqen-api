package main

import (
	"path/filepath"
	"testing"
)

func loadRef(t *testing.T, name string) ([]Entry, *Problems) {
	t.Helper()
	p := &Problems{}
	return Load([]string{filepath.Join("testdata", "refs", name)}, "/v1", p), p
}

func TestExternalResponseRefResolves(t *testing.T) {
	for name, want := range map[string]string{
		"ok_external.yaml": "429:Problem",
		"ok_alias.yaml":    "429:Problem",
		"ok_local.yaml":    "429:Thing",
	} {
		es, p := loadRef(t, name)
		if len(p.Errors) > 0 || len(es) != 1 {
			t.Fatalf("%s: errors %v entries %d", name, p.Errors, len(es))
		}
		if got := es[0].Route.ResponseSchemas; got != want {
			t.Errorf("%s: ResponseSchemas = %q, want %q", name, got, want)
		}
	}
}

func TestUnresolvableResponseRefFailsClosed(t *testing.T) {
	cases := map[string]string{
		"bad_missing_file.yaml":   "nothere.yaml",
		"bad_missing_target.yaml": "not found",
		"bad_missing_local.yaml":  "not found",
		"bad_cycle.yaml":          "cycle",
		"bad_selfloop.yaml":       "cycle",
		"bad_url.yaml":            "next to the fragment",
		"bad_abs.yaml":            "next to the fragment",
		"bad_pointer.yaml":        "not #/components/responses",
		"bad_nested.yaml":         "not #/components/responses",
		"bad_noptr.yaml":          "not #/components/responses",
	}
	for name, sub := range cases {
		es, p := loadRef(t, name)
		if len(es) != 0 || !hasMsg(p.Errors, sub) {
			t.Errorf("%s: want error containing %q, entries %d errors %v", name, sub, len(es), p.Errors)
		}
	}
}

func TestDocSetParsesSharedFileOnce(t *testing.T) {
	ds := newDocSet()
	a, err := ds.load("testdata/refs/shared.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := ds.load("testdata/refs/./shared.yaml")
	a["marker"] = true
	if b["marker"] != true {
		t.Error("shared file was parsed twice")
	}
	if _, err := ds.load("testdata/refs/absent.yaml"); err == nil {
		t.Error("missing file must be an error")
	}
}

// The committed contract must resolve its response refs, including the shared RateLimited.
func TestCommittedContractResolvesSharedResponses(t *testing.T) {
	p := &Problems{}
	files, err := expand("../../../contract/*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	es := Load(files, "/v1", p)
	if len(p.Errors) > 0 || len(p.Warnings) > 0 || len(es) != 2 {
		t.Fatalf("errors %v warnings %v operations %d", p.Errors, p.Warnings, len(es))
	}
	if got := es[0].Route.ResponseSchemas; got != "200:Health,429:Problem,503:Health" {
		t.Errorf("getHealth responses = %q", got)
	}
}
