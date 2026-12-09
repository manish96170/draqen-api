//go:build dbtest

package audit_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// One oversized string no longer drops the whole payload: the other keys survive, the stored text is within the bound, and the sealed payload hash verifies.
func TestOversizedStringIsCutNotTheWholePayload(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	en := entry("note.edited")
	en.Before = json.RawMessage(`{"title":"keep me","body":"` + strings.Repeat("ü", 9000) + `","n":7}`)
	en.After = json.RawMessage(`{"title":"keep me too","body":"` + strings.Repeat("w", 20000) + `"}`)
	r.e.write(t, ws, en)
	var title, nn string
	var lb, la int
	if err := r.e.admin.QueryRow(context.Background(), `SELECT before->>'title', before->>'n', octet_length(before::text), octet_length(after::text) FROM audit_payloads WHERE workspace_id = $1`, ws).Scan(&title, &nn, &lb, &la); err != nil {
		t.Fatal(err)
	}
	if title != "keep me" || nn != "7" || lb > 16384 || la > 16384 {
		t.Fatalf("%q %q %d %d", title, nn, lb, la)
	}
	if c := r.e.count(t, `SELECT count(*) FROM audit_payloads WHERE workspace_id = $1 AND before->>'body' LIKE '%…[truncated % bytes]' AND (after->>'_truncated')::boolean`, ws); c != 1 {
		t.Fatal("the cut strings carry no suffix or the marker is missing")
	}
	if _, _, err := r.e.sealer(t, 0, r.clk).SealWorkspace(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	if _, err := r.anchorer(t, r.store, 0).AnchorWorkspace(context.Background(), ws); err != nil {
		t.Fatal(err)
	}
	if rep, err := appVerify(t, r, ws, payloadVerifier(r)); err != nil || rep.PayloadsVerified != 1 || !rep.OK() {
		t.Fatalf("%v %+v", err, rep)
	}
}
