package runtimecfg

import (
	"reflect"
	"strings"
	"testing"
)

func TestEveryProfileDefaultIsInItsOwnMatrixRow(t *testing.T) {
	for p, d := range profDefaults {
		r, ok := matrix[p]
		if !ok {
			t.Fatalf("no matrix row for %s", p)
		}
		for name, pair := range map[string]struct {
			v    string
			from []string
		}{"queue": {d.queue, r.queue}, "sched": {d.sched, r.sched}, "obj": {d.obj, r.obj}, "keys": {d.keys, r.keys}, "push": {d.push, r.push}, "collab": {d.collab, r.collab}} {
			if !contains(pair.from, pair.v) {
				t.Errorf("%s default %s %q is outside the matrix", p, name, pair.v)
			}
		}
	}
	if len(profDefaults) != len(matrix) {
		t.Error("profile tables differ")
	}
}

// Matrix values must be kinds the schema accepts (the provider enums are the single list; there is no adapter registry yet).
func TestMatrixKindsAreSchemaEnums(t *testing.T) {
	enum := func(path string) []string {
		var sf reflect.StructField
		v := reflect.TypeOf(Config{})
		for _, part := range strings.Split(path, ".") {
			for i := 0; i < v.NumField(); i++ {
				if v.Field(i).Tag.Get("yaml") == part {
					sf = v.Field(i)
					v = sf.Type
					break
				}
			}
		}
		return strings.Split(sf.Tag.Get("enum"), ",")
	}
	for p, r := range matrix {
		for path, kinds := range map[string][]string{"queue.provider": r.queue, "scheduler.source": r.sched, "objects.provider": r.obj, "keys.provider": r.keys,
			"realtime.push": r.push, "realtime.collab": r.collab, "mail.in.provider": r.mailIn} {
			for _, k := range kinds {
				if !contains(enum(path), k) {
					t.Errorf("%s: %s %q is not in the enum", p, path, k)
				}
			}
		}
	}
}

func TestRefSchemes(t *testing.T) {
	ok := map[string]string{"env://DB_APP": "env", "file:///etc/x": "file", "ssm:///a/b": "ssm", "gcpsm://projects/p/secrets/s": "gcpsm", "ocivault://v/s": "ocivault", "vault://kv/data/x": "vault"}
	for v, want := range ok {
		if got, p := RefScheme("x", v); p != nil || got != want {
			t.Errorf("%s: %v %v", v, got, p)
		}
	}
	bad := map[string]string{"": CodeInlineSecret, "hunter2": CodeInlineSecret, "postgres" + "://u:p@h/d": CodeInlineSecret, "ftp://x": CodeBadRef, "env://": CodeBadRef,
		"env://lower": CodeBadRef, "env://PGPASSWORD": CodeOwnerDSN, "env://DB_MIGRATE_DSN_SSM": CodeOwnerDSN, "file://rel": CodeBadRef, "ssm:///a b": CodeBadRef,
		"vault://u@h/x": CodeBadRef, "file:///a/../b": CodeBadRef, "ssm:///x?versionId=1": CodeBadRef}
	for v, code := range bad {
		if _, p := RefScheme("x", v); p == nil || p.Code != code {
			t.Errorf("%q: %v want %s", v, p, code)
		}
	}
}

func TestEnvNamesDocumented(t *testing.T) {
	names := EnvNames()
	for _, w := range []string{"DRAQEN__QUEUE__PROVIDER", "DRAQEN__OBJECTS__BUCKETS__FILES", "DRAQEN__DB__POOL__MAX", "DRAQEN__MAIL__OUT__CREDENTIALS_REF"} {
		if !contains(names, w) {
			t.Errorf("%s missing", w)
		}
	}
	for _, n := range names {
		if Denied(strings.TrimPrefix(n, EnvPrefix)) && strings.Contains(n, "MIGRATE") {
			t.Errorf("override %s names an owner credential", n)
		}
	}
}
