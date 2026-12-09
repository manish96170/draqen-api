//go:build dbtest

package audit_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
)

// appVerify runs the verifier as draqen_app under the workspace context, the role that may read audit_payloads.
func appVerify(t *testing.T, r *rig, ws uuid.UUID, v audit.Verifier) (audit.Report, error) {
	t.Helper()
	ctx := context.Background()
	tx, err := r.e.app.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT app.set_context($1, $2, 'internal', 'user')`, ws, uuid.New()); err != nil {
		t.Fatal(err)
	}
	return v.Verify(ctx, tx, ws)
}

const awkward = `Ana "Q" \ é <&> 😀`

// filled returns a workspace whose payload rows hold personal data written before sealing, as U69's writer will: the stored payload_hash is the
// hash of the filled row (awkward strings included), then the chain is sealed and anchored.
func filled(t *testing.T, r *rig, n int) uuid.UUID {
	t.Helper()
	ws := uuid.New()
	r.e.seed(t, ws, n, 1)
	ctx := context.Background()
	if _, err := r.e.admin.Exec(ctx, `UPDATE audit_payloads SET actor_label = $2, target_label = E'a\n\t\u0001\u007f b', ip = '10.1.2.3', user_agent = 'ua/1' WHERE workspace_id = $1`, ws, awkward); err != nil {
		t.Fatal(err)
	}
	r.e.attack(t, `UPDATE audit_log l SET payload_hash = sha256(convert_to(audit.payload_canonical(p), 'UTF8')) FROM audit_payloads p WHERE l.workspace_id = $1 AND p.id = l.id AND p.created_at = l.created_at`, ws)
	if _, _, err := r.e.sealer(t, 0, r.clk).SealWorkspace(ctx, ws); err != nil {
		t.Fatal(err)
	}
	if _, err := r.anchorer(t, r.store, 0).AnchorWorkspace(ctx, ws); err != nil {
		t.Fatal(err)
	}
	return ws
}

var payloadVerifier = func(r *rig) audit.Verifier { return audit.Verifier{Store: r.store, CheckPayloads: true} }

// A payload that matches its hash is verified, one that was changed after sealing is found at its sequence, and the claim "PayloadsChecked" is only
// made when the check ran.
func TestPayloadHashIsRecomputed(t *testing.T) {
	r := newRig(t)
	ws := filled(t, r, 3)
	rep, err := appVerify(t, r, ws, payloadVerifier(r))
	if err != nil || rep.PayloadsVerified != 3 || !rep.PayloadsChecked || rep.PayloadsUnavailable != 0 {
		t.Fatalf("%v %+v", err, rep)
	}
	if rep, err = appVerify(t, r, ws, audit.Verifier{Store: r.store}); err != nil || rep.PayloadsChecked || rep.PayloadsVerified != 0 {
		t.Fatalf("a verifier that did not look must not say it did: %v %+v", err, rep)
	}
	for name, sql := range map[string]string{"label": `actor_label = 'forged'`, "ip": `ip = '10.9.9.9'`, "agent": `user_agent = 'x'`, "target": `target_label = NULL`} {
		if _, err := r.e.admin.Exec(context.Background(), `UPDATE audit_payloads SET `+sql+` WHERE workspace_id = $1 AND id = (SELECT id FROM audit_log WHERE workspace_id = $1 AND workspace_seq = 2)`, ws); err != nil {
			t.Fatal(err)
		}
		if rep, err := appVerify(t, r, ws, payloadVerifier(r)); err == nil || rep.FirstBadSeq != 2 {
			t.Fatalf("%s: payload edit accepted: %v %+v", name, err, rep)
		}
		if _, err := r.e.admin.Exec(context.Background(), `UPDATE audit_payloads SET actor_label = $2, target_label = E'a\n\t\u0001\u007f b', ip = '10.1.2.3', user_agent = 'ua/1' WHERE workspace_id = $1`, ws, awkward); err != nil {
			t.Fatal(err)
		}
	}
}

// Erasure leaves the chain valid; a tombstone that still holds data, a dropped payload row and are counted, never verified.
func TestPayloadErasureAndUnavailable(t *testing.T) {
	r := newRig(t)
	ws := filled(t, r, 3)
	ctx := context.Background()
	erase := `UPDATE audit_payloads SET actor_label = NULL, target_label = NULL, ip = NULL, user_agent = NULL, erased_at = now() WHERE workspace_id = $1`
	still := `UPDATE audit_payloads SET erased_at = now() WHERE workspace_id = $1`
	for _, tc := range []struct {
		name, sql string
		ok        bool
		erased    int64
		unavail   int64
	}{{"erased", erase, true, 3, 0}, {"dropped", `DELETE FROM audit_payloads WHERE workspace_id = $1`, false, 0, 3}} {
		r2 := newRig(t)
		w := filled(t, r2, 3)
		if _, err := r2.e.admin.Exec(ctx, tc.sql, w); err != nil {
			t.Fatal(err)
		}
		rep, err := appVerify(t, r2, w, payloadVerifier(r2))
		if (err == nil) != tc.ok || (!tc.ok && !errors.Is(err, audit.ErrIncomplete)) || rep.PayloadsErased != tc.erased || rep.PayloadsUnavailable != tc.unavail || rep.PayloadsVerified != 0 {
			t.Fatalf("%s: %v %+v", tc.name, err, rep)
		}
	}
	if _, err := r.e.admin.Exec(ctx, still, ws); err != nil {
		t.Fatal(err)
	}
	if rep, err := appVerify(t, r, ws, payloadVerifier(r)); err == nil || rep.FirstBadSeq == 0 {
		t.Fatalf("a tombstone that still holds data was accepted: %v %+v", err, rep)
	}
	r3 := newRig(t)
	w3 := filled(t, r3, 2)
	if _, err := r3.e.admin.Exec(ctx, `UPDATE audit_payloads SET after = '{"x":1}' WHERE workspace_id = $1`, w3); err != nil {
		t.Fatal(err)
	}
	if rep, err := appVerify(t, r3, w3, payloadVerifier(r3)); err == nil || rep.OK() || rep.FirstBadSeq != 1 || errors.Is(err, audit.ErrIncomplete) {
		t.Fatalf("an after added behind the hash is a finding at its sequence (U69: before and after are recomputed): %v %+v", err, rep)
	}
}

// The Go form equals audit.payload_canonical (migration 100) byte for byte, on awkward strings and on an erased row.
func TestPayloadCanonicalEqualsTheSQLFunction(t *testing.T) {
	r := newRig(t)
	ws := filled(t, r, 2)
	ctx := context.Background()
	if _, err := r.e.admin.Exec(ctx, `UPDATE audit_payloads SET erased_at = '2026-12-03 10:00:00.123456+00', actor_label = NULL WHERE id = (SELECT id FROM audit_log WHERE workspace_id = $1 AND workspace_seq = 2)`, ws); err != nil {
		t.Fatal(err)
	}
	if _, err := r.e.admin.Exec(ctx, `UPDATE audit_payloads SET before = '{"b":[1,{"z":"é\u0001","a":null}],"a":true}', after = '[]' WHERE workspace_id = $1 AND erased_at IS NULL`, ws); err != nil {
		t.Fatal(err)
	}
	rows, err := r.e.admin.Query(ctx, `SELECT id, created_at, actor_label, target_label, host(ip), user_agent, erased_at, before, after, audit.payload_canonical(p) FROM audit_payloads p WHERE workspace_id = $1`, ws)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var p struct {
			id                 uuid.UUID
			created            time.Time
			actor, tgt, ip, ua *string
			erased             *time.Time
			before, after      []byte
			sql                string
		}
		if err := rows.Scan(&p.id, &p.created, &p.actor, &p.tgt, &p.ip, &p.ua, &p.erased, &p.before, &p.after, &p.sql); err != nil {
			t.Fatal(err)
		}
		got, err := audit.PayloadCanonical(ws, p.id, p.created, p.actor, p.tgt, p.ip, p.ua, p.erased, p.before, p.after)
		if err != nil || string(got) != p.sql {
			t.Fatalf("Go and SQL differ\n go %s\nsql %s (%v)", got, p.sql, err)
		}
		n++
	}
	if err := rows.Err(); err != nil || n != 2 {
		t.Fatalf("%d rows: %v", n, err)
	}
}
