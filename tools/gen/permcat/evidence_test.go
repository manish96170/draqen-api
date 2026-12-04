package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func permText(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/permissions.merged.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestM04RequiredSections(t *testing.T) {
	txt := permText(t)
	for name, src := range map[string]string{
		"renamed atoms":        strings.Replace(txt, "\natoms:", "\natomz:", 1),
		"renamed entitlements": strings.Replace(txt, "\nentitlement_keys:", "\nentitlement_keyz:", 1),
		"missing both":         "catalog_version: 2\n",
		"duplicate atoms":      txt + "atoms:\n",
	} {
		if _, err := parse("f", []byte(src)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestM05GrantValidation(t *testing.T) {
	txt := permText(t)
	bad := strings.Replace(txt, `"OW": "A"`, `"OW": "ANYTHING"`, 1)
	if _, err := parse("f", []byte(bad)); err == nil {
		t.Error("invalid grant cell accepted")
	}
	dup := strings.Replace(txt, "    audit:", "    plan: \"core\"\n    audit:", 1)
	if _, err := parse("f", []byte(dup)); err == nil {
		t.Error("duplicate record key accepted")
	}
}

func TestM03StaleMergedYAMLRejected(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(dir+"/tools", 0o755)
	_ = os.WriteFile(dir+"/permissions.merged.yaml", []byte(permText(t)), 0o644)
	_ = os.WriteFile(dir+"/tools/merge.py", []byte("import os\nh=os.path.dirname(os.path.abspath(__file__))\nopen(os.path.join(os.path.dirname(h),'permissions.merged.yaml'),'w').write('atoms:\\n')\n"), 0o644)
	err := run([]string{"-catalog", dir, "-out", dir + "/o.go"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "stale") {
		t.Errorf("stale merged YAML not detected: %v", err)
	}
}
