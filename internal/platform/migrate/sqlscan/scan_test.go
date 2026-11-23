package sqlscan

import (
	"strings"
	"testing"
)

func texts(s Stmt) string {
	var out []string
	for _, t := range s.Toks {
		out = append(out, t.Text)
	}
	return strings.Join(out, " ")
}

func TestScanSplitsAndNormalizes(t *testing.T) {
	src := "-- +goose Up\nCreate TABLE \"Mixed\" (a int); /* drop /* nested */ table x; */\nSELECT 'it''s; not', E'a\\';b', $$ x; y $$, $t$ z $t$;\nSELECT $1"
	r, err := Scan(src)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`create table Mixed ( a int )`, `select it's; not , a\';b , x; y  , z  `, `select $ 1`}
	if len(r.Stmts) != 3 {
		t.Fatalf("got %d statements", len(r.Stmts))
	}
	for i, w := range want {
		got := strings.Join(strings.Fields(texts(r.Stmts[i])), " ")
		if got != strings.Join(strings.Fields(w), " ") {
			t.Errorf("stmt %d = %q, want %q", i, got, w)
		}
	}
	if r.Stmts[0].Section != "up" || r.Stmts[0].Src != `Create TABLE "Mixed" (a int)` {
		t.Errorf("section/src: %q %q", r.Stmts[0].Section, r.Stmts[0].Src)
	}
}

func TestScanFailsClosed(t *testing.T) {
	bad := map[string]string{
		"unterminated string": "SELECT 'x", "unterminated ident": `SELECT "x`, "unterminated comment": "SELECT 1 /* x",
		"unterminated dollar": "SELECT $a$ x", "meta command": "\\i other.sql", "nul": "SELECT\x001",
		"unicode ident": `SELECT U&"d\0061t"`, "begin atomic": "CREATE FUNCTION f() RETURNS int BEGIN ATOMIC SELECT 1; END",
		"marker in stmt": "SELECT 1\n-- +notx\n, 2", "trailing marker": "SELECT 1; -- +notx",
	}
	for name, src := range bad {
		if _, err := Scan(src); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestMarkers(t *testing.T) {
	r, err := Scan("-- +module: issues\n-- +goose Up\nSELECT 1;\n-- +goose Down\nSELECT 2;\n-- +depends: a@1, b@2\n")
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, m := range r.Markers {
		got = append(got, m.Key+"="+m.Val)
	}
	if strings.Join(got, "|") != "module=issues|goose=Up|goose=Down|depends=a@1, b@2" {
		t.Fatalf("markers %v", got)
	}
	if r.Stmts[1].Section != "down" || r.Markers[3].Stmts != 2 {
		t.Fatal("sections wrong")
	}
}

func TestKeywordsHiddenFromQuotesAndComments(t *testing.T) {
	r, err := Scan(`SELECT "drop", 'drop' -- drop table x
/* drop */ FROM t`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tok := range r.Stmts[0].Toks {
		if tok.Is("drop") {
			t.Fatal("drop must not be a keyword token")
		}
	}
}
