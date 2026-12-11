package main

import (
	"path"
	"strings"
)

// Shared infrastructure: a change here can break any suite, so the whole pipeline runs.
var fullPrefixes = []string{
	"internal/platform/db/", "internal/platform/testkit/", ".github/", "tools/ci/", "tools/dbshard/",
	"catalogs-snapshot/", "schemas/"}

var fullFiles = map[string]bool{"go.mod": true, "go.sum": true, "Makefile": true, ".tool-versions": true, "modules.yaml": true}

// Root files that only the lint and security jobs read.
var lintOnlyFiles = map[string]bool{
	".gitignore": true, ".editorconfig": true, ".gitleaksignore": true, ".golangci.yml": true, ".spectral.yaml": true,
	"LICENSE": true, "THIRD-PARTY-NOTICES.md": true,
}

// Directories without Go packages whose content no Go test reads (deploy/cdk has its own cdk-synth job).
var lintOnlyDirs = []string{"deploy/cdk/", "deploy/compose/", "deploy/neon/", "deploy/gcp/", "deploy/helm/", "docs/", "perf/", "sdk/"}

func (c *classifier) file(f string) {
	base := path.Base(f)
	switch {
	case fullFiles[f] || base == "modules.yaml" || hasAnyPrefix(f, fullPrefixes):
		c.full(f, "shared infrastructure")
	case strings.HasPrefix(f, "contract/"):
		c.contractFile(f)
	case hasAnyPrefix(f, []string{"db/migrations/", "db/queries/", "deploy/sql/"}):
		c.dbFile(f)
	case strings.HasPrefix(f, "deploy/examples/"):
		c.pkgs(f, "runtime config examples are read by its tests", "./internal/platform/runtimecfg/...")
	case f == "CLAUDE.md" || f == "AGENTS.md":
		c.pkgs(f, "agent guide is checked by a test", "./tools/agentdocs/...")
	case lintOnlyFiles[f] || isDoc(f):
		c.why("`%s`: docs or lint config => lint and security only", f)
	case hasAnyPrefix(f, lintOnlyDirs):
		if _, ok := c.g.Owner(f); ok {
			c.goPkg(f)
		} else {
			c.why("`%s`: no Go package => lint and security only", f)
		}
	default:
		c.goPkg(f)
	}
}

func (c *classifier) contractFile(f string) {
	c.contract = true
	c.pkgs(f, "contract fragment", "./contract/...", "./tools/contract/...", "./tools/gen/routes/...", "./cmd/dq/...", "./cmd/internal/boot/...")
	if strings.HasSuffix(f, ".go") {
		c.goPkg(f)
	}
}

func (c *classifier) dbFile(f string) {
	c.dbtest = true
	c.pkgs(f, "database change runs every dbtest shard", "./internal/platform/migrate/...", "./tools/lint/...")
}

func isDoc(f string) bool {
	if strings.Contains(f, "/testdata/") || strings.HasPrefix(f, "testdata/") {
		return false
	}
	return strings.HasSuffix(f, ".md") || strings.HasPrefix(f, "docs/")
}

func hasAnyPrefix(f string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(f, p) || f == strings.TrimSuffix(p, "/") {
			return true
		}
	}
	return false
}
