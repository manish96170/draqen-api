//go:build dbtest

package audit_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// asTenant runs fn in one draqen_app transaction under the context of ws and commits it; an error from fn rolls back.
func (e *env) asTenant(t testing.TB, ws uuid.UUID, fn func(ctx context.Context, q db.Querier) error) error {
	t.Helper()
	ctx := context.Background()
	tx, err := e.app.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op
	if _, err := tx.Exec(ctx, `SELECT app.set_context($1, $2, 'internal', 'user')`, ws, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if err := fn(ctx, tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (e *env) write(t testing.TB, ws uuid.UUID, en audit.Entry) audit.Written {
	t.Helper()
	var w audit.Written
	err := e.asTenant(t, ws, func(ctx context.Context, q db.Querier) (err error) { w, err = audit.WritePayload(ctx, q, en); return })
	if err != nil {
		t.Fatalf("%+v: %v", en, err)
	}
	return w
}

func entry(action string) audit.Entry {
	return audit.Entry{Action: action, Level: "security", TargetType: "member", TargetID: uuid.New(), Meta: map[string]any{"v": 1, "via": "api"},
		ActorLabel: "Ana Example <ana@example.test>", TargetLabel: "Bo Example", IP: netip.MustParseAddr("2001:db8::7"), UserAgent: "ua/1 (Test)",
		Before: json.RawMessage(`{"role":"member","pass` + `word":"hunter2-plain"}`), After: json.RawMessage(`{"role":"admin","note":"Bearer abcdefgh12345678"}`)}
}

// The personal fields are written to audit_payloads and nowhere else, the audit row holds ids and enums, and the sealed chain verifies the payload
// hash, which now covers before and after.
func TestWritePayloadStoresPersonalFieldsInPayloadsOnly(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	en := entry("member.role_changed")
	for i := 0; i < 2; i++ {
		en.TargetID = uuid.New()
		if w := r.e.write(t, ws, en); !w.Inserted || w.ID == uuid.Nil {
			t.Fatalf("%+v", w)
		}
	}
	var label, ip, after string
	var n int64
	if err := r.e.admin.QueryRow(context.Background(), `SELECT count(*), min(actor_label), min(host(ip)), min(after::text) FROM audit_payloads WHERE workspace_id = $1`, ws).Scan(&n, &label, &ip, &after); err != nil {
		t.Fatal(err)
	}
	if n != 2 || label != en.ActorLabel || ip != "2001:db8::7" || after != `{"note": "[redacted]", "role": "admin"}` {
		t.Fatalf("payload rows: %d %q %q %q", n, label, ip, after)
	}
	for _, personal := range []string{"Ana Example", "ana@example.test", "Bo Example", "2001:db8", "ua/1", "hunter2", "admin"} {
		if c := r.e.count(t, `SELECT count(*) FROM audit_log l WHERE workspace_id = $1 AND to_jsonb(l)::text LIKE '%' || $2 || '%'`, ws, personal); c != 0 {
			t.Errorf("%q reached audit_log (%d rows)", personal, c)
		}
	}
	if _, _, err := r.e.sealer(t, 0, r.clk).SealWorkspace(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	if _, err := r.anchorer(t, r.store, 0).AnchorWorkspace(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	rep, err := appVerify(t, r, ws, payloadVerifier(r))
	if err != nil || rep.PayloadsVerified != 2 || rep.PayloadsUnavailable != 0 || !rep.OK() {
		t.Fatalf("%v %+v", err, rep)
	}
	r.e.attack(t, `UPDATE audit_payloads SET after = '{"role":"owner"}' WHERE workspace_id = $1 AND id = (SELECT id FROM audit_log WHERE workspace_id = $1 AND workspace_seq = 1)`, ws)
	if rep, err = appVerify(t, r, ws, payloadVerifier(r)); err == nil || rep.FirstBadSeq != 1 {
		t.Fatalf("a changed after was accepted: %v %+v", err, rep)
	}
}

// The idempotency id writes one pair of rows however often it is retried; a retry with another meaning is refused; another workspace is its own scope.
func TestWritePayloadIsIdempotent(t *testing.T) {
	r := newRig(t)
	ws, other := uuid.New(), uuid.New()
	en := entry("member.removed")
	en.ID = audit.IdempotencyID(ws, "req-1", en.Action, en.TargetID)
	first := r.e.write(t, ws, en)
	for i := 0; i < 3; i++ {
		if again := r.e.write(t, ws, en); again.Inserted || again.ID != first.ID || !first.Inserted {
			t.Fatalf("retry %d: %+v then %+v", i, first, again)
		}
	}
	if a, p := r.e.count(t, `SELECT count(*) FROM audit_log WHERE workspace_id = $1`, ws), r.e.count(t, `SELECT count(*) FROM audit_payloads WHERE workspace_id = $1`, ws); a != 1 || p != 1 {
		t.Fatalf("%d audit rows, %d payload rows", a, p)
	}
	bad := en
	bad.Action = "member.other"
	err := r.e.asTenant(t, ws, func(ctx context.Context, q db.Querier) error { _, err := audit.WritePayload(ctx, q, bad); return err })
	if st := state(err); st != "23505" {
		t.Fatalf("a reused id with another action: %v", err)
	}
	if w := r.e.write(t, other, en); !w.Inserted || w.ID != en.ID {
		t.Fatalf("the same id in another workspace must be its own row: %+v", w)
	}
	var rolled audit.Written
	_ = r.e.asTenant(t, ws, func(ctx context.Context, q db.Querier) (err error) {
		fresh := entry("member.added")
		rolled, err = audit.WritePayload(ctx, q, fresh)
		return errors.New("roll back")
	})
	if !rolled.Inserted || r.e.count(t, `SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND id = $2`, ws, rolled.ID) != 0 {
		t.Fatal("a rolled back write left a row (RULE-1: the audit row lives and dies with the caller's transaction)")
	}
}

// Over-long text and oversized before/after are bounded by the writer, and the function refuses what skips the writer.
func TestWritePayloadBounds(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	en := entry("member.bounds")
	en.ActorLabel, en.TargetLabel, en.UserAgent = strings.Repeat("é", 400), strings.Repeat("x", 300), strings.Repeat("u", 999)
	en.Before = json.RawMessage(`{"blob":"` + strings.Repeat("z", 40000) + `","k":1}`)
	r.e.write(t, ws, en)
	var la, lt, lu, lb, bf int
	var before string
	if err := r.e.admin.QueryRow(context.Background(), `SELECT char_length(actor_label), char_length(target_label), char_length(user_agent), octet_length(before::text), before::text FROM audit_payloads WHERE workspace_id = $1`, ws).
		Scan(&la, &lt, &lu, &lb, &before); err != nil {
		t.Fatal(err)
	}
	bf = len(before)
	if la != 256 || lt != 256 || lu != 256 || lb != bf || bf > audit.MaxPayloadBytes || !strings.Contains(before, `"_truncated": true`) || !strings.Contains(before, `"k": 1`) || !strings.Contains(before, `…[truncated `) {
		t.Fatalf("%d %d %d %d: %.80s", la, lt, lu, lb, before)
	}
	fit := entry("member.fits")
	fit.Before = json.RawMessage(`{"a":"` + strings.Repeat("y", 16000) + `"}`)
	r.e.write(t, ws, fit)
	if r.e.count(t, `SELECT count(*) FROM audit_payloads WHERE workspace_id = $1 AND before ? 'a'`, ws) != 1 {
		t.Fatal("a value just under the bound was truncated")
	}
	call := `SELECT * FROM audit.write('x.y', 'log', 'success', NULL, NULL, '{}', NULL, $1, NULL, NULL, NULL, $2::jsonb, NULL)`
	for name, args := range map[string][]any{"label": {strings.Repeat("a", 257), nil}, "before": {nil, `{"a":"` + strings.Repeat("b", 16400) + `"}`},
		"fraction": {nil, `{"a":1.5}`}, "deep": {nil, `[[[[[[[[1]]]]]]]]`}, "huge int": {nil, `{"a":9007199254740993}`}} {
		err := r.e.asTenant(t, ws, func(ctx context.Context, q db.Querier) error { _, err := q.Exec(ctx, call, args...); return err })
		if st := state(err); st != "54000" && st != "22023" {
			t.Errorf("%s: %v", name, err)
		}
	}
}
