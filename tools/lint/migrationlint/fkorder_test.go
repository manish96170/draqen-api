package main

import "testing"

func fkRules(fs []finding) int {
	n := 0
	for _, f := range fs {
		if f.Rule == "fk-module-order" {
			n++
		}
	}
	return n
}

func TestFKModuleOrder(t *testing.T) {
	const v1, v2 = "20260101000000_a.sql", "20260102000000_b.sql"
	tab := func(name, fk string) string {
		return "CREATE TABLE " + name + " (id uuid PRIMARY KEY, ref_id uuid" + fk + ");\n"
	}
	ref := func(to string) string { return " REFERENCES " + to + " (id)" }
	cases := []struct {
		name  string
		files map[string]string
		want  int
	}{
		{"declared earlier module", map[string]string{"m/" + v1: tab("pm", ""), "n/" + v1: tab("pn", ref("pm"))}, 0},
		{"backward fk", map[string]string{"m/" + v1: tab("pm", ref("pn")), "n/" + v1: tab("pn", "")}, 1},
		{"undeclared module", map[string]string{"m/" + v1: tab("pm", ""), "o/" + v1: tab("po", ref("pm"))}, 1},
		{"later module not declared", map[string]string{"m/" + v1: tab("pm", ref("po")), "o/" + v1: tab("po", "")}, 1},
		{"fk to platform", map[string]string{"platform/" + v1: tab("pp", ""), "m/" + v1: tab("pm", ref("pp"))}, 0},
		{"platform file references module", map[string]string{"m/" + v1: tab("pm", ""), "platform/" + v1: tab("pp", ref("pm"))}, 1},
		{"same module", map[string]string{"m/" + v1: tab("pm", "") + tab("qm", ref("pm"))}, 0},
		{"alter in later module", map[string]string{"m/" + v1: tab("pm", ""), "n/" + v1: tab("pn", "") +
			"ALTER TABLE pn ADD CONSTRAINT k FOREIGN KEY (ref_id) REFERENCES pm (id);"}, 0},
		{"alter in earlier module to later", map[string]string{"m/" + v1: tab("pm", ""), "n/" + v1: tab("pn", ""),
			"m/" + v2: "ALTER TABLE pm ADD CONSTRAINT k FOREIGN KEY (ref_id) REFERENCES pn (id);"}, 1},
		{"unknown target is not this rule", map[string]string{"m/" + v1: tab("pm", ref("ghosts"))}, 0},
	}
	for _, c := range cases {
		if got := fkRules(lintTree(t, c.files)); got != c.want {
			t.Errorf("%s: %d fk-module-order findings, want %d", c.name, got, c.want)
		}
	}
}
