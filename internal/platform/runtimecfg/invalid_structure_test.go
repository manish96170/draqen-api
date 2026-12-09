package runtimecfg

import "testing"

func TestInvalidStructure(t *testing.T) {
	runInvalid(t, []invalidCase{
		{"unknown key", add("\nwhat: 1\n"), []string{CodeUnknownKey + "@what"}},
		{"unknown nested key", rep("queue: { provider: postgres }", "queue: { provider: postgres, nope: 1 }"), []string{CodeUnknownKey + "@queue.nope"}},
		{"duplicate key", add("\nstage: dev\n"), []string{CodeDuplicateKey + "@stage"}},
		{"anchor", rep("stage: prod", "stage: &s prod"), []string{CodeUnsafeYAML + "@stage"}},
		{"alias", rep("stage: prod", "stage: &s prod\nedge: {verify_header: *s}"), []string{CodeUnsafeYAML + "@stage", CodeUnsafeYAML + "@edge.verify_header"}},
		{"merge key", rep("queue: { provider: postgres }", "queue: { <<: {provider: postgres} }"), []string{CodeUnsafeYAML + "@queue"}},
		{"custom tag", rep("stage: prod", "stage: !secret prod"), []string{CodeUnsafeYAML + "@stage"}},
		{"two documents", add("---\nversion: 1\n"), []string{CodeMultiDoc + "@"}},
		{"not a mapping", func(string) string { return "- a\n- b\n" }, []string{CodeBadType + "@"}},
		{"wrong type", rep("max: 10", "max: [1]"), []string{CodeBadType + "@"}},
		{"inline secret key", rep("db:\n", "db:\n  password: hunter2\n"), []string{CodeInlineSecret + "@db.password"}},
		{"inline dsn key", rep("db:\n", "db:\n  app_dsn: x\n"), []string{CodeInlineSecret + "@db.app_dsn"}},
		{"owner dsn key", rep("db:\n", "db:\n  migrate_dsn_ref: file:///x\n"), []string{CodeOwnerDSN + "@db.migrate_dsn_ref"}},
		{"libpq key", add("\nPGPASSWORD: x\n"), []string{CodeOwnerDSN + "@PGPASSWORD"}},
	})
}
