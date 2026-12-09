//go:build dbtest

package audit_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// fixtures are assembled at run time so that no secret scanner reads them as credentials
var stripeLike = "sk" + "_live_" + "0123456789ab"
var jwtLike = "ey" + "JhbGciOiJIUzI1.eyJzdWIiOiIxMjM0.c2lnbmF0dXJl"
var secrets = []string{"hunter2-plain", "abcdefgh12345678", stripeLike, jwtLike, "s3cr3t-value", "cfg-ciphertext"}

// A secret never lands in plain: not under a secret-like key, not under an innocent key (token-shaped values), not in a nested array, and a caller that
// skips the redactor (a direct call of the function) is refused by the database.
func TestSecretsNeverLandInPlain(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	en := entry("webhook.updated")
	en.Before = json.RawMessage(`{"url":"https://hooks.example.test/x","Pass` + `word":"hunter2-plain","nested":[{"client_` + `secret":"s3cr3t-value"}],"config_` + `enc":"cfg-ciphertext"}`)
	en.After = json.RawMessage(`{"memo":"` + stripeLike + `","list":["Bearer abcdefgh12345678",{"jwt":"` + jwtLike + `"}]}`)
	r.e.write(t, ws, en)
	for _, s := range secrets {
		if c := r.e.count(t, `SELECT count(*) FROM audit_payloads p WHERE workspace_id = $1 AND to_jsonb(p)::text LIKE '%' || $2 || '%'`, ws, s); c != 0 {
			t.Errorf("secret %q is stored in plain", s)
		}
		if c := r.e.count(t, `SELECT count(*) FROM audit_log l WHERE workspace_id = $1 AND to_jsonb(l)::text LIKE '%' || $2 || '%'`, ws, s); c != 0 {
			t.Errorf("secret %q reached audit_log", s)
		}
	}
	if c := r.e.count(t, `SELECT count(*) FROM audit_payloads WHERE workspace_id = $1 AND before @> '{"Password":"[redacted]","url":"https://hooks.example.test/x"}'`, ws); c != 1 {
		t.Fatal("redaction removed more than the secrets")
	}
	call := `SELECT * FROM audit.write('x.y', 'log', 'success', NULL, NULL, '{}', NULL, NULL, NULL, NULL, NULL, $1::jsonb, NULL)`
	for name, v := range map[string]string{"plain": `{"password":"x"}`, "nested": `{"a":[{"apiKey":"x"}]}`, "api_key": `{"api-key":"x"}`, "object": `{"token":{"v":"[redacted]"}}`} {
		err := r.e.asTenant(t, ws, func(ctx context.Context, q db.Querier) error { _, err := q.Exec(ctx, call, v); return err })
		if st := state(err); st != "22023" {
			t.Errorf("%s: a secret-like key with a value was accepted by the function: %v", name, err)
		}
	}
	err := r.e.asTenant(t, ws, func(ctx context.Context, q db.Querier) error {
		_, err := q.Exec(ctx, call, `{"password":"[redacted]"}`)
		return err
	})
	if err != nil {
		t.Errorf("the redaction marker itself is refused: %v", err)
	}
}

// The workspace is the context of the transaction, never an argument: a write lands in that workspace only, is invisible to another, and without a
// context is refused. The idempotency lookup is scoped too: another workspace's id is not an answer.
func TestWritePayloadTenantIsolation(t *testing.T) {
	r := newRig(t)
	a, b := uuid.New(), uuid.New()
	wa := r.e.write(t, a, entry("a.did"))
	wb := r.e.write(t, b, entry("b.did"))
	for ws, want := range map[uuid.UUID]uuid.UUID{a: wa.ID, b: wb.ID} {
		if c := r.e.count(t, `SELECT count(*) FROM audit_payloads WHERE workspace_id = $1 AND id = $2`, ws, want); c != 1 {
			t.Errorf("%s misses its own payload", ws)
		}
	}
	seen := -1
	if err := r.e.asTenant(t, b, func(ctx context.Context, q db.Querier) error {
		return q.QueryRow(ctx, `SELECT (SELECT count(*) FROM audit_payloads WHERE id = $1) + (SELECT count(*) FROM audit_log WHERE id = $1)`, wa.ID).Scan(&seen)
	}); err != nil || seen != 0 {
		t.Fatalf("workspace b sees workspace a's rows: %d %v", seen, err)
	}
	probe := entry("a.did")
	probe.ID = wa.ID
	if w := r.e.write(t, b, probe); !w.Inserted {
		t.Fatalf("workspace a's idempotency id answered workspace b: %+v", w)
	}
	if c := r.e.count(t, `SELECT count(*) FROM audit_payloads WHERE id = $1`, wa.ID); c != 2 {
		t.Fatalf("%d rows for the id", c)
	}
	_, err := r.e.app.Exec(context.Background(), `SELECT * FROM audit.write('x.y', 'log', 'success', NULL, NULL, '{}', NULL, 'Ana', NULL, NULL, NULL, NULL, NULL)`)
	if st := state(err); st != "42501" {
		t.Fatalf("a write without a workspace: %v", err)
	}
	if _, err := audit.WritePayload(context.Background(), r.e.app, audit.Entry{}); err == nil {
		t.Fatal("an entry without an action was sent")
	}
}
