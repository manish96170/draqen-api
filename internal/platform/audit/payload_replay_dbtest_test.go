//go:build dbtest

package audit_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// tryWrite is write without t.Fatal, for goroutines.
func (e *env) tryWrite(ws uuid.UUID, en audit.Entry) (w audit.Written, err error) {
	ctx := context.Background()
	tx, err := e.app.Begin(ctx)
	if err != nil {
		return w, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op
	if _, err = tx.Exec(ctx, `SELECT app.set_context($1, $2, 'internal', 'user')`, ws, uuid.New()); err != nil {
		return w, err
	}
	if w, err = audit.WritePayload(ctx, tx, en); err != nil {
		return w, err
	}
	return w, tx.Commit(ctx)
}

// A replay with the same content writes nothing; a replay whose action, level, outcome, target, metadata or any payload column differs is refused with 23505
// instead of answering inserted=false for a row that does not say what the caller said.
func TestReplayWithOtherContentIsRefused(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	en := entry("member.role_changed")
	en.ID = audit.IdempotencyID(ws, "req-7", en.Action, en.TargetID)
	if w := r.e.write(t, ws, en); !w.Inserted {
		t.Fatal("first write")
	}
	if w := r.e.write(t, ws, en); w.Inserted || w.ID != en.ID {
		t.Fatalf("same content: %+v", w)
	}
	for name, mut := range map[string]func(e *audit.Entry){
		"before":    func(e *audit.Entry) { e.Before = json.RawMessage(`{"role":"owner"}`) },
		"after":     func(e *audit.Entry) { e.After = json.RawMessage(`{"role":"viewer"}`) },
		"no after":  func(e *audit.Entry) { e.After = nil },
		"actor":     func(e *audit.Entry) { e.ActorLabel = "Mallory" },
		"target":    func(e *audit.Entry) { e.TargetLabel = "" },
		"agent":     func(e *audit.Entry) { e.UserAgent = "other/2" },
		"ip":        func(e *audit.Entry) { e.IP = e.IP.Next() },
		"level":     func(e *audit.Entry) { e.Level = "log" },
		"outcome":   func(e *audit.Entry) { e.Outcome = "denied" },
		"meta":      func(e *audit.Entry) { e.Meta = map[string]any{"v": 1, "via": "ui"} },
		"type":      func(e *audit.Entry) { e.TargetType = "team" },
		"target id": func(e *audit.Entry) { e.TargetID = uuid.New() },
		"action":    func(e *audit.Entry) { e.Action = "member.other" },
	} {
		other := en
		mut(&other)
		if _, err := r.e.tryWrite(ws, other); state(err) != "23505" {
			t.Errorf("%s: a replay with other content: %v", name, err)
		}
	}
	if a, p := r.e.count(t, `SELECT count(*) FROM audit_log WHERE workspace_id = $1`, ws), r.e.count(t, `SELECT count(*) FROM audit_payloads WHERE workspace_id = $1`, ws); a != 1 || p != 1 {
		t.Fatalf("%d audit rows, %d payload rows", a, p)
	}
	r.e.attack(t, `UPDATE audit_payloads SET actor_label = NULL, target_label = NULL, ip = NULL, user_agent = NULL, before = NULL, after = NULL, erased_at = now() WHERE workspace_id = $1`, ws)
	if w, err := r.e.tryWrite(ws, en); err != nil || w.Inserted {
		t.Fatalf("a replay after erasure of the payload: %+v %v", w, err)
	}
}

// Concurrent writers of one id: exactly one inserts. With the same content the others get inserted=false; with different content they are refused.
func TestConcurrentReplays(t *testing.T) {
	r := newRig(t)
	for _, differ := range []bool{false, true} {
		ws := uuid.New()
		var wg sync.WaitGroup
		res := make([]audit.Written, 8)
		errs := make([]error, 8)
		for i := range res {
			en := entry("member.race")
			en.TargetID = uuid.MustParse("00000000-0000-0000-0000-0000000000f1")
			en.ID = uuid.MustParse("00000000-0000-0000-0000-0000000000f2")
			if differ {
				en.After = json.RawMessage(`{"n":` + strings.Repeat("1", 1+i) + `}`)
			}
			wg.Add(1)
			go func() { defer wg.Done(); res[i], errs[i] = r.e.tryWrite(ws, en) }()
		}
		wg.Wait()
		ins, bad := 0, 0
		for i := range res {
			switch {
			case errs[i] == nil && res[i].Inserted:
				ins++
			case errs[i] != nil && state(errs[i]) == "23505":
				bad++
			case errs[i] != nil:
				t.Errorf("differ=%v writer %d: %v", differ, i, errs[i])
			}
		}
		wantBad := 0
		if differ {
			wantBad = 7
		}
		if ins != 1 || bad != wantBad {
			t.Errorf("differ=%v: %d inserted, %d refused", differ, ins, bad)
		}
		if a, p := r.e.count(t, `SELECT count(*) FROM audit_log WHERE workspace_id = $1`, ws), r.e.count(t, `SELECT count(*) FROM audit_payloads WHERE workspace_id = $1`, ws); a != 1 || p != 1 {
			t.Errorf("differ=%v: %d audit rows, %d payload rows", differ, a, p)
		}
	}
}

// There is no unique key on (workspace_id, id), so an idempotency id needs READ COMMITTED; a write without an id is fine at any level.
func TestIdempotencyIDNeedsReadCommitted(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	for _, iso := range []pgx.TxIsoLevel{pgx.RepeatableRead, pgx.Serializable, pgx.ReadCommitted} {
		ws := uuid.New()
		for _, withID := range []bool{true, false} {
			tx, err := r.e.app.BeginTx(ctx, pgx.TxOptions{IsoLevel: iso})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, `SELECT app.set_context($1, $2, 'internal', 'user')`, ws, uuid.New()); err != nil {
				t.Fatal(err)
			}
			en := entry("member.iso")
			if withID {
				en.ID = uuid.New()
			}
			_, err = audit.WritePayload(ctx, db.Querier(tx), en)
			wantErr := withID && iso != pgx.ReadCommitted
			if wantErr && state(err) != "0A000" || !wantErr && err != nil {
				t.Errorf("%s withID=%v: %v", iso, withID, err)
			}
			_ = tx.Rollback(ctx)
		}
	}
}
