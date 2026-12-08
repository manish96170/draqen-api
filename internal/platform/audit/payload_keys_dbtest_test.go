//go:build dbtest

package audit_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// keyCases are keys the two key tests (Go and SQL) must agree on; true = secret-like.
var keyCases = map[string]bool{
	"password": true, "pwd": true, "signing_key": true, "Signing-Key": true, "bearer": true, "pass_word": true, "PASS.WORD": true, "passwd": true, "passphrase": true,
	"api_key": true, "apiKey": true, "client-secret": true, "Authorization": true, "Cookie": true, "private_key": true, "config_enc": true, "credentials": true,
	"ｔｏｋｅｎ": true, "ＡＰＩ＿ＫＥＹ": true, "to\u200bken": true, "pa\u00adss\u2060word": true, "t\u043eken": true, "s\u0435cret": true, "\u03b1pi_key": true,
	"refresh_t\u043eken_id": true, "tok en": true, "ｐａｓｓ＿ｗｏｒｄ": true,
	"name": false, "role": false, "ключ": false, "пароль": false, "Größe": false, "label": false, "url": false, "": false, "tok": false, "ｎａｍｅ": false,
}

// The Go and the SQL key test give the same answer on every case (homoglyph, fullwidth, invisible and separator spellings included).
func TestSecretKeyGoEqualsSQL(t *testing.T) {
	r := newRig(t)
	for k, want := range keyCases {
		var got bool
		if err := r.e.admin.QueryRow(context.Background(), `SELECT audit.secret_key($1)`, k).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want || audit.SecretKey(k) != want {
			t.Errorf("%q: SQL %v, Go %v, want %v", k, got, audit.SecretKey(k), want)
		}
	}
}

// A caller that skips the Go redactor (a direct call of the function) is refused for every spelling of a secret key, and the Go writer stores the same
// keys redacted.
func TestSecretKeySpellingsNeverLandInPlain(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	call := `SELECT * FROM audit.write('x.y', 'log', 'success', NULL, NULL, '{}', NULL, NULL, NULL, NULL, NULL, $1::jsonb, NULL)`
	for k, secret := range keyCases {
		if !secret || strings.ContainsAny(k, `"\`) {
			continue
		}
		doc, _ := json.Marshal(map[string]any{k: "plain-value-9"})
		err := r.e.asTenant(t, ws, func(ctx context.Context, q db.Querier) error { _, err := q.Exec(ctx, call, string(doc)); return err })
		if state(err) != "22023" {
			t.Errorf("%q: the function accepted a plain value: %v", k, err)
		}
		en := entry("key.spelling")
		en.Before = doc
		r.e.write(t, ws, en)
	}
	if n := r.e.count(t, `SELECT count(*) FROM audit_payloads WHERE workspace_id = $1 AND before::text LIKE '%plain-value-9%'`, ws); n != 0 {
		t.Fatalf("%d payloads hold a plain value under a secret key", n)
	}
	if n := r.e.count(t, `SELECT count(*) FROM audit_payloads WHERE workspace_id = $1 AND before IS NOT NULL`, ws); n < 20 {
		t.Fatalf("only %d redacted payloads were stored", n)
	}
}

// Nesting: the Go redactor and the database allow the same depth (8: a container there must be empty), and what Redact returns is accepted by the database
// and canonicalised to the same text.
func TestDepthGoEqualsSQL(t *testing.T) {
	r := newRig(t)
	for in, ok := range map[string]bool{`[[[[[[[[]]]]]]]]`: true, `[[[[[[[1]]]]]]]`: true, `[[[[[[[[1]]]]]]]]`: false, `{"a":{"a":{"a":{"a":{"a":{"a":{"a":{}}}}}}}}`: true,
		`{"a":{"a":{"a":{"a":{"a":{"a":{"a":{"a":1}}}}}}}}`: false} {
		var out string
		err := r.e.admin.QueryRow(context.Background(), `SELECT audit.canon_json($1::jsonb, 1)`, in).Scan(&out)
		if (err == nil) != ok {
			t.Errorf("%s: SQL accepts = %v, want %v (%v)", in, err == nil, ok, err)
		}
		red, rerr := audit.Redact(json.RawMessage(in))
		if rerr != nil {
			t.Fatal(rerr)
		}
		var again string
		if err := r.e.admin.QueryRow(context.Background(), `SELECT audit.canon_json($1::jsonb, 1, true)`, string(red)).Scan(&again); err != nil || again != string(red) {
			t.Errorf("%s: Redact gave %s, SQL canonical %s (%v)", in, red, again, err)
		}
		if ok && out != string(red) {
			t.Errorf("%s: SQL %s, Go %s", in, out, red)
		}
	}
}
