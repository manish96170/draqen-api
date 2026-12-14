package main

import (
	"os"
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
	if len(p.Errors) > 0 || len(p.Warnings) > 0 || len(es) < 3 {
		t.Fatalf("errors %v warnings %v operations %d", p.Errors, p.Warnings, len(es))
	}
	for _, e := range es {
		if e.Route.OperationID == "getHealth" && e.Route.ResponseSchemas != "200:Health,429:Problem,503:Health" {
			t.Errorf("getHealth responses = %q", e.Route.ResponseSchemas)
		}
	}
}

func TestSiblingBoundary(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	out := filepath.Join(dir, "out")
	for _, d := range []string{sub, out} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	body := []byte("components:\n  responses:\n    X: {description: x}\n")
	for _, f := range []string{filepath.Join(sub, "ok.yaml"), filepath.Join(out, "secret.yaml")} {
		if err := os.WriteFile(f, body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(out, "secret.yaml"), filepath.Join(sub, "link.yaml")); err != nil {
		t.Fatal(err)
	}
	frag := filepath.Join(sub, "frag.yaml")
	ref := "#/components/responses/X"
	if _, err := newDocSet().resolveResponse(frag, map[string]any{}, "ok.yaml"+ref); err != nil {
		t.Errorf("sibling rejected: %v", err)
	}
	for _, name := range []string{"../out/secret.yaml", "./ok.yaml", "a/ok.yaml", "..", `..\\out\\secret.yaml`, "link.yaml"} {
		if _, err := newDocSet().resolveResponse(frag, map[string]any{}, name+ref); err == nil {
			t.Errorf("%q was accepted", name)
		}
	}
}

func TestMalformedResponseRefValues(t *testing.T) {
	for _, v := range []any{123, "", true, []any{"x"}} {
		doc := map[string]any{"components": map[string]any{"responses": map[string]any{"B": map[string]any{"$ref": v}}}}
		if _, err := newDocSet().resolveResponse("f.yaml", doc, "#/components/responses/B"); err == nil {
			t.Errorf("alias value %#v accepted", v)
		}
	}
}
