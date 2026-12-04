package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodSetting = `settings:
  - key: a.b
    category: c
    value_type: bool
    json_schema: {type: boolean}
    default_value: true
    scopes: [workspace]
`

func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func failure(t *testing.T, files map[string]string) string {
	t.Helper()
	_, _, err := gen(t, tree(t, files))
	if err == nil {
		t.Fatal("expected an error")
	}
	return err.Error()
}

func TestBadFixtures(t *testing.T) {
	set := func(old, new string) string { return strings.Replace(goodSetting, old, new, 1) }
	const sp = "internal/m/registry/settings.yaml"
	const pp = "internal/m/registry/permissions.yaml"
	const ep = "internal/m/registry/events.yaml"
	cases := []struct{ name, file, body, want string }{
		{"unknown atom", pp, "permissions:\n  - atom: nope.create\n", pp + ":2: unknown permission atom"},
		{"atom typo field", pp, "permissions:\n  - atom: issue.create\n    entitlment: core\n", pp + ":3: unknown field"},
		{"unknown entitlement", pp, "permissions:\n  - atom: issue.create\n    entitlement: nope\n", pp + ":3: unknown entitlement key"},
		{"renamed section", pp, "permissionz:\n  - atom: issue.create\n", pp + ":1: unknown field \"permissionz\""},
		{"extra top-level section", pp, "permissions:\n  - atom: issue.create\nextra: 1\n", pp + ":3: unknown field \"extra\""},
		{"empty section", pp, "permissions: []\n", pp + ":1: \"permissions\": must be a non-empty list"},
		{"wrong section for file", ep, "permissions:\n  - atom: x\n", ep + ":1: unknown field \"permissions\""},
		{"duplicate top-level", pp, "permissions:\n  - atom: issue.create\npermissions:\n  - atom: issue.delete\n", pp + ":3:"},
		{"duplicate field", pp, "permissions:\n  - atom: issue.create\n    atom: issue.delete\n", pp + ":3: duplicate field \"atom\" (first at line 2)"},
		{"bad yaml", pp, "permissions:\n  - atom: [\n", pp + ":"},
		{"non-string atom", pp, "permissions:\n  - atom: 5\n", pp + ":2: field \"atom\" must be a non-empty string"},
		{"not a mapping", pp, "- a\n", pp + ":1: file must be a mapping"},
		{"unknown registry file", "internal/m/registry/retention.yaml", "x: 1\n", "internal/m/registry/retention.yaml:1: unknown registry file"},
		{"unknown event", ep, "events:\n  - {type: nope.x, role: emit}\n", ep + ":2: unknown event type"},
		{"bad role", ep, "events:\n  - {type: issue.created, role: send}\n", ep + ":2: role \"send\" must be emit or consume"},
		{"missing role", ep, "events:\n  - {type: issue.created}\n", ep + ":1: missing required field \"role\""},
		{"dup event in module", ep, "events:\n  - {type: issue.created, role: consume}\n  - {type: issue.created, role: consume}\n", ep + ":3: duplicate event consumer"},
		{"bad key", sp, set("a.b", "A_b"), sp + ":2: key \"A_b\""},
		{"bad value_type", sp, set("bool", "float"), sp + ":4: unknown value_type"},
		{"bad scope", sp, set("[workspace]", "[org]"), sp + ":7: unknown scope"},
		{"duplicate scope", sp, set("[workspace]", "[user, user]"), sp + ":7: duplicate scope"},
		{"empty scopes", sp, set("[workspace]", "[]"), sp + ":7: \"scopes\" must be a non-empty list"},
		{"missing scopes", sp, strings.Replace(goodSetting, "    scopes: [workspace]\n", "", 1), sp + ":2: missing required field \"scopes\""},
		{"missing default", sp, strings.Replace(goodSetting, "    default_value: true\n", "", 1), sp + ":2: missing required field \"default_value\""},
		{"default wrong type", sp, set("default_value: true", "default_value: \"yes\""), sp + ":6: default_value must be a bool"},
		{"default not in enum", sp, strings.NewReplacer("bool", "enum", "{type: boolean}", "{enum: [a, b]}", "default_value: true", "default_value: c").Replace(goodSetting), sp + ":6: default_value is not one of"},
		{"default violates maximum", sp, strings.NewReplacer("bool", "int", "{type: boolean}", "{type: integer, minimum: 1, maximum: 10}", "default_value: true", "default_value: -5").Replace(goodSetting), sp + ":6: default_value violates json_schema"},
		{"invalid schema", sp, set("{type: boolean}", "not_a_schema"), sp + ":5: json_schema"},
		{"bad schema type keyword", sp, set("{type: boolean}", "{type: nonsense}"), sp + ":5: json_schema"},
		{"second yaml document", pp, "permissions:\n  - atom: issue.create\n---\npermissions:\n  - atom: issue.delete\n", pp + ":3: additional YAML document"},
		{"second doc unknown section", sp, goodSetting + "---\nextra: 1\n", sp + ":8: additional YAML document"},
		{"bad writer", sp, goodSetting + "    writer: root\n", sp + ":8: unknown writer"},
		{"bad inherit group", sp, goodSetting + "    inherit_group: x\n", sp + ":8: unknown inherit_group"},
		{"bad feature key", sp, goodSetting + "    feature_key: nope\n", sp + ":8: unknown entitlement key"},
		{"bad plan", sp, goodSetting + "    min_plan: Gold\n", sp + ":8: unknown plan"},
		{"bad lockable", sp, goodSetting + "    lockable: maybe\n", sp + ":8: field \"lockable\" must be true or false"},
		{"bad deprecated_at", sp, goodSetting + "    deprecated_at: yesterday\n", sp + ":8: deprecated_at"},
		{"unknown setting field", sp, goodSetting + "    scope: x\n", sp + ":8: unknown field \"scope\""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := failure(t, map[string]string{c.file: c.body}); !strings.Contains(got, c.want) {
				t.Fatalf("error %q does not contain %q", got, c.want)
			}
		})
	}
}

func TestDuplicatesAcrossModulesFailWithFileLine(t *testing.T) {
	cases := []struct{ name, file, a, b, want string }{
		{"atom", "permissions.yaml", "permissions:\n  - atom: issue.create\n", "permissions:\n  - atom: issue.create\n",
			`internal/b/registry/permissions.yaml:2: duplicate permission atom "issue.create" (first declared at internal/a/registry/permissions.yaml:2)`},
		{"setting", "settings.yaml", goodSetting, goodSetting,
			`internal/b/registry/settings.yaml:2: duplicate setting key "a.b" (first declared at internal/a/registry/settings.yaml:2)`},
		{"emitter", "events.yaml", "events:\n  - {type: issue.created, role: emit}\n", "events:\n  - {type: issue.created, role: emit}\n",
			`internal/b/registry/events.yaml:2: duplicate event emitter "issue.created" (first declared at internal/a/registry/events.yaml:2)`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := failure(t, map[string]string{"internal/a/registry/" + c.file: c.a, "internal/b/registry/" + c.file: c.b})
			if !strings.Contains(got, c.want) {
				t.Fatalf("error %q does not contain %q", got, c.want)
			}
		})
	}
}

func TestConsumersMayRepeatAcrossModules(t *testing.T) {
	ev := "events:\n  - {type: issue.created, role: consume}\n"
	if _, _, err := gen(t, tree(t, map[string]string{"internal/a/registry/events.yaml": ev, "internal/b/registry/events.yaml": ev})); err != nil {
		t.Fatal(err)
	}
}

func TestAllErrorsReportedInStableOrder(t *testing.T) {
	files := map[string]string{
		"internal/b/registry/permissions.yaml": "permissions:\n  - atom: x.y\n",
		"internal/a/registry/permissions.yaml": "permissions:\n  - atom: z.z\n",
	}
	first := failure(t, files)
	if strings.Index(first, "internal/a/") > strings.Index(first, "internal/b/") || strings.Count(first, "\n") != 1 {
		t.Fatalf("errors not complete and ordered:\n%s", first)
	}
	if again := failure(t, files); again != first {
		t.Fatal("error output is not deterministic")
	}
}

func TestDriftWhenModuleYAMLChanges(t *testing.T) {
	root := tree(t, map[string]string{"internal/a/registry/permissions.yaml": "permissions:\n  - atom: issue.create\n"})
	out, _, err := gen(t, root)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(root, "internal/a/registry/permissions.yaml"), []byte("permissions:\n  - atom: issue.delete\n"), 0o644)
	args := []string{"-root", root, "-catalog", "testdata/catalog", "-no-verify", "-out", out, "-check"}
	if err := run(args, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("changed registry file must be drift: %v", err)
	}
}

func TestNoRegistryFilesGivesEmptyTables(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "internal"), 0o755)
	_, stdout, err := gen(t, root)
	if err != nil || stdout != "registries: 0 modules, 0 permissions, 0 settings, 0 event declarations\n" {
		t.Fatalf("%q %v", stdout, err)
	}
}
