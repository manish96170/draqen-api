package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestCommandRefusesReviewerProbes runs the built command (so requireGrantBlock is on, as in CI) against a copy of the real migrations plus one probe file.
func TestCommandRefusesReviewerProbes(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "migrationlint")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	hdr := "-- +module: platform\n-- +phase: expand\n-- +goose Up\n"
	cases := []struct{ name, sql, want string }{
		{"clean tree", "", ""},
		{"fake grant block by role name", "CREATE TABLE draqen_app (id int);\nGRANT SELECT ON jobs TO draqen_app;\n", "grant-block"},
		{"set_config overload", "CREATE FUNCTION app.set_context() RETURNS text LANGUAGE sql SET search_path = pg_catalog AS $f$ SELECT set_config('app.workspace_id', '00000000-0000-0000-0000-00000000000b', false) $f$;\nREVOKE ALL ON FUNCTION app.set_context() FROM PUBLIC;\n", "function-body"},
		{"function granted only to an intended role (PUBLIC keeps EXECUTE)", "CREATE FUNCTION app.review_public() RETURNS int LANGUAGE sql SET search_path = pg_catalog AS $f$ SELECT 1 $f$;\nGRANT EXECUTE ON FUNCTION app.review_public() TO draqen_app;\n", "grant-block"},
		{"overload covered by another signature", "CREATE FUNCTION app.review_overload(a int) RETURNS int LANGUAGE sql SET search_path = pg_catalog AS $f$ SELECT 1 $f$;\nREVOKE ALL ON FUNCTION app.review_overload(text) FROM PUBLIC;\n", "grant-block"},
		{"function with the exact REVOKE", "CREATE FUNCTION app.review_ok(a int) RETURNS int LANGUAGE sql SET search_path = pg_catalog AS $f$ SELECT 1 $f$;\nREVOKE ALL ON FUNCTION app.review_ok(int) FROM PUBLIC;\nGRANT EXECUTE ON FUNCTION app.review_ok(int) TO draqen_app;\n", ""},
		{"function without grant block", "CREATE FUNCTION app.probe() RETURNS int LANGUAGE sql SET search_path = pg_catalog AS $f$ SELECT 1 $f$;\n", "grant-block"},
	}
	for _, c := range cases {
		root := t.TempDir()
		if err := os.CopyFS(filepath.Join(root, "db", "migrations"), os.DirFS("../../../db/migrations")); err != nil {
			t.Fatal(err)
		}
		if c.sql != "" {
			p := filepath.Join(root, "db", "migrations", "platform", "20260101000600_probe.sql")
			if err := os.WriteFile(p, []byte(hdr+c.sql), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		out, err := exec.Command(bin, "-root", root).CombinedOutput()
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(string(out), c.want)) {
			t.Errorf("%s: err=%v out=%s", c.name, err, out)
		}
	}
}
