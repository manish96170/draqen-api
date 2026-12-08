package audit_test

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/audit"
)

// Keys are folded before they are matched: fullwidth and compatibility letters, case, separators, invisible characters, and a key that mixes ASCII with
// Greek or Cyrillic letters (homoglyphs NFKC keeps) all count; a key in one script, or an ordinary key, does not.
func TestRedactFoldsKeys(t *testing.T) {
	for _, k := range []string{"pwd", "signing_key", "Signing-Key", "bearer", "pass_word", "PASS.WORD", "ｔｏｋｅｎ", "ＡＰＩ＿ＫＥＹ", "to\u200bken", "pa\u00adss\u2060word",
		"t\u043eken", "s\u0435cret", "\u03b1pi_key", "refresh_t\u043eken_id"} {
		if got := redact(t, `{"`+k+`":"v","x":1}`); !strings.Contains(got, `":"[redacted]"`) {
			t.Errorf("%q kept its value: %s", k, got)
		}
	}
	for _, k := range []string{"name", "role", "ключ", "пароль", "Größe", "label"} {
		if got := redact(t, `{"`+k+`":"v"}`); strings.Contains(got, "[redacted]") {
			t.Errorf("%q was redacted: %s", k, got)
		}
	}
}

// The deepest level a value may sit at is maxDepth (8): a container there must be empty, anything else is replaced; the database says the same.
func TestRedactDepth(t *testing.T) {
	if got := redact(t, `[[[[[[[[]]]]]]]]`); got != `[[[[[[[[]]]]]]]]` {
		t.Errorf("empty container at the deepest level: %s", got)
	}
	if got := redact(t, `[[[[[[[[1]]]]]]]]`); got != `[[[[[[["[truncated]"]]]]]]]` {
		t.Errorf("non-empty container at the deepest level: %s", got)
	}
	if got := redact(t, `[[[[[[[1]]]]]]]`); got != `[[[[[[[1]]]]]]]` {
		t.Errorf("a scalar at the deepest level: %s", got)
	}
}

// One list, two places: the part set of the Go redactor equals the one of audit.secret_key in the migration, and the depth constants agree.
func TestSecretKeyPartsEqualTheSQLList(t *testing.T) {
	b, err := os.ReadFile("../../../db/migrations/platform/20260101000810_audit_payload_writer.sql")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "CREATE FUNCTION audit.secret_key")
	m := regexp.MustCompile(`~ '\(([a-z|]+)\)'`).FindStringSubmatch(src[i:])
	if i < 0 || m == nil {
		t.Fatal("audit.secret_key or its part list not found")
	}
	sql := strings.Split(m[1], "|")
	goParts := append([]string(nil), audit.SecretKeyParts...)
	sort.Strings(sql)
	sort.Strings(goParts)
	if strings.Join(sql, ",") != strings.Join(goParts, ",") {
		t.Errorf("Go parts %v, SQL parts %v", goParts, sql)
	}
	if !strings.Contains(src, fmt.Sprintf("IF p_depth > %d THEN", audit.MaxDepth)) {
		t.Errorf("audit.canon_json does not allow the depth %d of canon.go", audit.MaxDepth)
	}
}
