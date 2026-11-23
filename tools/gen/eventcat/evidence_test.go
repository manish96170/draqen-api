package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func fixtureText(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/events.merged.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func generated(t *testing.T) string {
	t.Helper()
	out, _, err := gen(t)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	return string(b)
}

func TestM01AuditAndRoutingEmitted(t *testing.T) {
	g := generated(t)
	for _, want := range []string{"Audit", "Consumers", "Topics", "events-analytics", "events-rules", "Audit: true"} {
		if !strings.Contains(g, want) {
			t.Errorf("generated table lacks %q", want)
		}
	}
}

func TestM02RuntimeVisibility(t *testing.T) {
	g := generated(t)
	for _, want := range []string{`Visibility: "internal"`, `Visibility: "customer"`, `Profile: "P-ISSUE"`, `VisNote: "when visible to customer"`} {
		if !strings.Contains(g, want) {
			t.Errorf("generated table lacks %s", want)
		}
	}
	if strings.Contains(g, `Visibility: "I"`) || strings.Contains(g, `Visibility: "C:`) {
		t.Error("raw catalogue notation leaked into Visibility")
	}
	for _, bad := range []string{"I (", "C:", "C:X-1", "internal", "Ix"} {
		if _, _, _, ok := decodeVisibility(bad); ok {
			t.Errorf("decodeVisibility accepted %q", bad)
		}
	}
}

func TestRoutingConditionalAuditAndSIEM(t *testing.T) {
	var e Event
	routing(&e, "AU (security) SIEM RT")
	if !e.Audit || e.AuditNote != "security" || len(e.Consumers) != 3 || len(e.Topics) != 1 || e.Topics[0] != "events-audit-siem.fifo" {
		t.Errorf("got %+v", e)
	}
}

func TestM04RequiredSections(t *testing.T) {
	src := strings.Replace(fixtureText(t), "\nevents:", "\neventz:", 1)
	if _, err := parseEvents("f", []byte(src)); err == nil {
		t.Error("renamed events: section accepted as an empty catalogue")
	}
	if _, err := parseEvents("f", []byte("catalog_version: 2\n")); err == nil {
		t.Error("missing events: section accepted")
	}
	if _, err := parseEvents("f", []byte(fixtureText(t)+"events:\n")); err == nil {
		t.Error("duplicate events: section accepted")
	}
}

func TestM05ColumnValidation(t *testing.T) {
	txt := fixtureText(t)
	cases := map[string]string{
		"unknown visibility":   strings.Replace(txt, `visibility: "I"`, `visibility: "galaxy"`, 1),
		"malformed consumers":  strings.Replace(txt, `consumers_other: "OB"`, `consumers_other: {bad`, 1),
		"duplicate record key": strings.Replace(txt, "    webhook: \"—\"\n", "    webhook: \"—\"\n    webhook: \"—\"\n", 1),
	}
	for name, src := range cases {
		if _, err := parseEvents("f", []byte(src)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestM03StaleMergedYAMLRejected(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(dir+"/tools", 0o755)
	os.WriteFile(dir+"/events.merged.yaml", []byte(fixtureText(t)), 0o644)
	os.WriteFile(dir+"/tools/merge.py", []byte("import os\nh=os.path.dirname(os.path.abspath(__file__))\nopen(os.path.join(os.path.dirname(h),'events.merged.yaml'),'w').write('events:\\n')\n"), 0o644)
	err := run([]string{"-catalog", dir, "-out", dir + "/o.go"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "stale") {
		t.Errorf("stale merged YAML not detected: %v", err)
	}
}
