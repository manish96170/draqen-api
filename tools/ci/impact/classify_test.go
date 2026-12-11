package main

import (
	"strings"
	"testing"
)

// testGraph: internal/platform/db <- internal/issues <- cmd/internal/boot; tools/gen/routes alone; tests/roles only has dbtest files.
func testGraph() *Graph {
	g := NewGraph()
	for _, p := range []string{"internal/platform/db", "internal/issues", "internal/issues/api", "cmd/internal/boot", "tools/gen/routes",
		"tools/lint/rawsqllint", "tools/lint/lockorderlint", "tools/agentdocs", "contract", "cmd/dq", "internal/platform/runtimecfg", "tests/roles", "tests/lockorder", "cmd/server"} {
		g.All[p] = true
		if p != "tests/roles" && p != "tests/lockorder" {
			g.Default[p] = true
		}
	}
	g.AddEdge("internal/issues", "internal/platform/db")
	g.AddEdge("internal/issues/api", "internal/issues")
	g.AddEdge("cmd/internal/boot", "internal/issues/api")
	g.AddEdge("cmd/server", "cmd/internal/boot")
	g.AddEdge("tests/roles", "internal/platform/db")
	return g
}

type want struct {
	unit, dbtest, contract, lockorder, full bool
	pkgs                                    string // substring of unit packages, "" = no check
}

var classifyCases = []struct {
	name  string
	files []string
	want  want
}{
	{"docs only", []string{"docs/ADR.md", "README.md", "db/README.md"}, want{}},
	{"workflow readme is shared infra", []string{".github/workflows/README.md"}, want{true, true, true, true, true, "./..."}},
	{"claude md runs agentdocs only", []string{"CLAUDE.md"}, want{unit: true, pkgs: "./tools/agentdocs/..."}},
	{"internal module change", []string{"internal/issues/api/handler_x.go"}, want{unit: true, dbtest: true, lockorder: true, pkgs: "./cmd/server"}},
	{"leaf change under cmd skips dbtest", []string{"cmd/server/main.go"}, want{unit: true, pkgs: "./cmd/server"}},
	{"dq command feeds the contract job", []string{"cmd/dq/main.go"}, want{unit: true, contract: true, pkgs: "./cmd/dq"}},
	{"tools gen change skips dbtest", []string{"tools/gen/routes/load.go"}, want{unit: true, contract: true, pkgs: "./tools/gen/routes"}},
	{"tools lint runs dbtest and lockorder", []string{"tools/lint/rawsqllint/main.go"}, want{unit: true, dbtest: true, lockorder: true}},
	{"testdata belongs to its package", []string{"internal/issues/testdata/a.sql"}, want{unit: true, dbtest: true, lockorder: true, pkgs: "./internal/issues/api"}},
	{"dbtest only package", []string{"tests/roles/x_dbtest_test.go"}, want{dbtest: true}},
	{"contract fragment", []string{"contract/issues.yaml"}, want{unit: true, contract: true, pkgs: "./tools/contract/..."}},
	{"contract md", []string{"contract/PASTE-LOG/sla.md"}, want{unit: true, contract: true, pkgs: "./contract/..."}},
	{"contract go", []string{"contract/errors_test.go"}, want{unit: true, contract: true, pkgs: "./contract"}},
	{"migration", []string{"db/migrations/issues/20261210130000_x.sql"}, want{unit: true, dbtest: true, pkgs: "./tools/lint/..."}},
	{"role sql", []string{"deploy/sql/draqen_roles.sql"}, want{unit: true, dbtest: true}},
	{"runtime examples", []string{"deploy/examples/draqen.vm.yaml"}, want{unit: true, pkgs: "./internal/platform/runtimecfg/..."}},
	{"cdk only", []string{"deploy/cdk/lib/app.ts"}, want{}},
	{"module list", []string{"db/migrations/modules.yaml"}, want{true, true, true, true, true, ""}},
	{"root module list", []string{"modules.yaml"}, want{true, true, true, true, true, ""}},
	{"platform db", []string{"internal/platform/db/pool.go"}, want{true, true, true, true, true, ""}},
	{"testkit", []string{"internal/platform/testkit/security/x_test.go"}, want{true, true, true, true, true, ""}},
	{"go.mod", []string{"go.mod"}, want{true, true, true, true, true, ""}},
	{"go.sum", []string{"go.sum"}, want{true, true, true, true, true, ""}},
	{"makefile", []string{"Makefile"}, want{true, true, true, true, true, ""}},
	{"ci tooling", []string{"tools/ci/impact/main.go"}, want{true, true, true, true, true, ""}},
	{"dbshard", []string{"tools/dbshard/weights.txt"}, want{true, true, true, true, true, ""}},
	{"catalogs snapshot", []string{"catalogs-snapshot/MANIFEST.json"}, want{true, true, true, true, true, ""}},
	{"schemas", []string{"schemas/doc.go"}, want{true, true, true, true, true, ""}},
	{"new top level path means full", []string{"newdir/thing.txt"}, want{true, true, true, true, true, ""}},
	{"unknown root file means full", []string{"Dockerfile"}, want{true, true, true, true, true, ""}},
	{"deleted package means full", []string{"internal/gone/x.go"}, want{true, true, true, true, true, ""}},
	{"unmapped file next to docs means full", []string{"README.md", "newdir/x.sh"}, want{true, true, true, true, true, ""}},
	{"no files means full", nil, want{true, true, true, true, true, ""}},
	{"lint config", []string{".golangci.yml", ".gitleaksignore"}, want{}},
	{"markdown fixture in testdata is not a doc", []string{"internal/issues/testdata/case.md"}, want{unit: true, dbtest: true, lockorder: true}},
	{"mixed: docs plus internal", []string{"docs/ADR.md", "internal/issues/api/h.go"}, want{unit: true, dbtest: true, lockorder: true}},
}

func TestClassify(t *testing.T) {
	for _, c := range classifyCases {
		t.Run(c.name, func(t *testing.T) {
			d := Classify(c.files, testGraph())
			got := want{d.Unit, d.DBTest, d.Contract, d.Lockorder, d.Full, ""}
			w := c.want
			w.pkgs = ""
			if got != w {
				t.Fatalf("got %+v want %+v\nreasons: %v", got, w, d.Reasons)
			}
			if !d.Lint || !d.Security {
				t.Fatal("lint and security always run")
			}
			if c.want.pkgs != "" && !strings.Contains(strings.Join(d.UnitPackages, " "), c.want.pkgs) {
				t.Fatalf("unit packages %v lack %q", d.UnitPackages, c.want.pkgs)
			}
			if d.Full && strings.Join(d.UnitPackages, " ") != "./..." {
				t.Fatalf("full run needs ./..., got %v", d.UnitPackages)
			}
			if len(d.Reasons) == 0 {
				t.Fatal("a decision must say why")
			}
		})
	}
}

func TestDocsOnlySkipsUnit(t *testing.T) {
	d := Classify([]string{"docs/runbooks/partitions.md"}, testGraph())
	if d.Unit || d.DBTest || d.Contract || d.Full || len(d.UnitPackages) != 0 {
		t.Fatalf("docs only must run lint and security only: %+v", d)
	}
}

func TestUnitAlwaysCarriesTools(t *testing.T) {
	d := Classify([]string{"cmd/server/main.go"}, testGraph())
	if !strings.Contains(strings.Join(d.UnitPackages, " "), "./tools/...") {
		t.Fatalf("repo-wide guards missing: %v", d.UnitPackages)
	}
}
