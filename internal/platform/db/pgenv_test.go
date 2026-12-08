package db

import (
	"strings"
	"testing"
)

func TestAnyPGVariableIsRefusedByName(t *testing.T) {
	for _, name := range append([]string{"PGZZ_UNLISTED", "PG", "PGX"}, literalLibpq...) {
		err := CheckPGEnv([]string{"PATH=/bin", name + "=secret-value"})
		if err == nil || !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "secret-value") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := CheckPGEnv([]string{"PATH=/bin", "NOTPG=1", "HOME=/h", "DB_APP_DSN=x"}); err != nil {
		t.Fatalf("ordinary variables must pass: %v", err)
	}
}

func TestEveryRuntimePoolRefusesAnyPGVariable(t *testing.T) {
	old := environ
	t.Cleanup(func() { environ = old })
	for _, name := range append([]string{"PGZZ_UNLISTED"}, literalLibpq...) {
		environ = func() []string { return []string{name + "=x"} }
		for _, r := range runtimeRoles {
			if pc, err := buildPoolConfig(testCfg(ModePG), goodDSN, r); err == nil || pc != nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%s %s: %v", name, r, err)
			}
		}
	}
	environ = func() []string { return []string{"PATH=/bin"} }
	if _, err := buildPoolConfig(testCfg(ModePG), goodDSN, RoleMigrate); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateRoleKeepsItsOwnDSNHandling(t *testing.T) {
	old := environ
	t.Cleanup(func() { environ = old })
	environ = func() []string { return []string{"PGUSER=owner", "PGSERVICE=x"} }
	if _, err := buildPoolConfig(testCfg(ModePG), "postgres://m:p@localhost/d?sslmode=disable", RoleMigrate); err != nil {
		t.Fatalf("the migrate role is not subject to the runtime rule: %v", err)
	}
}

func TestLookupCheckNamesEveryLibpqVariable(t *testing.T) {
	for _, name := range literalLibpq {
		lookup := func(k string) (string, bool) { return "secret-value", k == name }
		if err := CheckLibpqLookup(lookup); err == nil || !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "secret-value") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := CheckLibpqLookup(func(string) (string, bool) { return "", false }); err != nil {
		t.Fatal(err)
	}
}
