//go:build dbtest

package queue_test

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Every refusing outcome of ops.claim_job_by_id: nothing is written and nothing but the outcome is returned (no token, workspace or payload).
func TestClaimByIDRefusalsWriteAndReturnNothing(t *testing.T) {
	admin, _, sys := startPG(t)
	sc := connect(t, sys)
	now, ws := time.Now().UTC(), uuid.New()
	past, future := now.Add(-time.Minute), now.Add(time.Hour)
	if r := callClaim(t, sc, uuid.New(), now); r.Outcome != "unknown" || r.Payload != nil || r.Token != nil {
		t.Fatalf("unknown id: %+v", r)
	}
	cases := []struct {
		name string
		spec jobSpec
		want string
	}{
		{"cancelled", jobSpec{state: "canceled"}, "cancelled"},
		{"succeeded", jobSpec{state: "succeeded"}, "finished"},
		{"dead", jobSpec{state: "dead"}, "finished"},
		{"failed", jobSpec{state: "failed"}, "finished"},
		{"not due", jobSpec{runAt: future}, "not_due"},
		{"live lease", jobSpec{state: "running", attempts: 1, lockedBy: "x:1", until: future}, "leased"},
		{"attempts used up", jobSpec{state: "running", attempts: 2, max: 2, lockedBy: "x:1", until: past}, "exhausted"},
	}
	for _, c := range cases {
		id := newJob(t, admin, &ws, c.spec)
		state, att := stateOf(t, admin, id)
		r := callClaim(t, sc, id, now)
		if r.Outcome != c.want || r.Token != nil || r.Payload != nil || r.WS != nil || r.Attempts != nil {
			t.Errorf("%s: %+v, want only the outcome %s", c.name, r, c.want)
		}
		if s2, a2 := stateOf(t, admin, id); s2 != state || a2 != att {
			t.Errorf("%s: the row changed from %s/%d to %s/%d", c.name, state, att, s2, a2)
		}
	}
}

// A claim is the Postgres claim: running, one attempt more, a fresh token in locked_by, the lease. The workspace is the row's whatever the session
// context says; the payload goes to the claimant only; a second claim of the same id is "leased" and gets nothing.
func TestClaimByIDClaimsOnceWithTheRowsWorkspace(t *testing.T) {
	admin, _, sys := startPG(t)
	sc := connect(t, sys)
	now, a, other := time.Now().UTC(), uuid.New(), uuid.New()
	id := newJob(t, admin, &a, jobSpec{})
	if _, err := sc.Exec(ctxBG, `SELECT set_config('app.workspace_id', $1, false)`, other.String()); err != nil {
		t.Fatal(err)
	}
	r := callClaim(t, sc, id, now)
	if r.Outcome != "claimed" || r.WS == nil || *r.WS != a || r.Attempts == nil || *r.Attempts != 1 || r.Payload == nil || !strings.Contains(*r.Payload, "SECRET") ||
		r.Token == nil || !strings.HasPrefix(*r.Token, "w:") {
		t.Fatalf("claim: %+v", r)
	}
	var by string
	var until time.Time
	if err := admin.QueryRow(ctxBG, `SELECT locked_by, locked_until FROM jobs WHERE id = $1 AND state = 'running' AND attempts = 1 AND started_at IS NOT NULL AND heartbeat_at IS NOT NULL`, id).Scan(&by, &until); err != nil ||
		by != *r.Token || !until.Equal(now.Add(5*time.Minute).Truncate(time.Microsecond)) {
		t.Fatalf("row: %v by %q until %v", err, by, until)
	}
	if again := callClaim(t, sc, id, now.Add(time.Second)); again.Outcome != "leased" || again.Payload != nil || again.Token != nil {
		t.Fatalf("second claim: %+v", again)
	}
	sys1 := newJob(t, admin, nil, jobSpec{}) // an instance job has no workspace
	if r := callClaim(t, sc, sys1, now); r.Outcome != "claimed" || r.WS != nil || r.Payload == nil {
		t.Fatalf("system job: %+v", r)
	}
}

// 16 claimers race for one job: exactly one gets it, the others get "leased" or "busy" and no payload. An expired lease is taken over with a new token
// and one more attempt, and the old token no longer finishes the row.
func TestClaimByIDRaceAndLeaseTakeover(t *testing.T) {
	admin, _, sys := startPG(t)
	ws, now := uuid.New(), time.Now().UTC()
	id := newJob(t, admin, &ws, jobSpec{})
	rows := make([]claimRow, 16)
	var wg sync.WaitGroup
	for i := range rows {
		c := connect(t, sys)
		wg.Add(1)
		go func() { defer wg.Done(); rows[i] = callClaim(t, c, id, now) }()
	}
	wg.Wait()
	won := ""
	for _, r := range rows {
		switch r.Outcome {
		case "claimed":
			won = *r.Token
		case "leased", "busy":
			if r.Payload != nil || r.Token != nil {
				t.Fatalf("a loser got data: %+v", r)
			}
		default:
			t.Fatalf("outcome %q", r.Outcome)
		}
	}
	if _, att := stateOf(t, admin, id); att != 1 || won == "" {
		t.Fatalf("attempts %d, winner %q", att, won)
	}
	sc := connect(t, sys)
	if r := callClaim(t, sc, id, now.Add(4*time.Minute)); r.Outcome != "leased" {
		t.Fatalf("inside the lease: %+v", r)
	}
	r := callClaim(t, sc, id, now.Add(6*time.Minute))
	if r.Outcome != "claimed" || *r.Attempts != 2 || *r.Token == won {
		t.Fatalf("takeover: %+v", r)
	}
	tag, err := sc.Exec(ctxBG, `UPDATE jobs SET state = 'succeeded' WHERE id = $1 AND locked_by = $2 AND state = 'running'`, id, won)
	if err != nil || tag.RowsAffected() != 0 {
		t.Fatalf("the old token finished the row: %v %d", err, tag.RowsAffected())
	}
}

// The group gate of the Postgres claim: a later row waits for the older queued row and for a running row of its group; another group is unaffected.
func TestClaimByIDGroupGate(t *testing.T) {
	admin, _, sys := startPG(t)
	sc := connect(t, sys)
	ws, now := uuid.New(), time.Now().UTC()
	first := newJob(t, admin, &ws, jobSpec{group: "g"})
	second := newJob(t, admin, &ws, jobSpec{group: "g"})
	solo := newJob(t, admin, &ws, jobSpec{group: "h"})
	for step, want := range []struct {
		id  uuid.UUID
		out string
	}{{second, "group_blocked"}, {solo, "claimed"}, {first, "claimed"}, {second, "group_blocked"}} {
		if r := callClaim(t, sc, want.id, now); r.Outcome != want.out {
			t.Fatalf("step %d: %+v, want %s", step, r, want.out)
		}
	}
}

func TestClaimByIDRefusesBadArguments(t *testing.T) {
	_, _, sys := startPG(t)
	sc := connect(t, sys)
	now := time.Now().UTC()
	for name, args := range map[string][]any{
		"no id": {nil, "w", now, now.Add(time.Minute)}, "no worker": {uuid.New(), "", now, now.Add(time.Minute)}, "lease not after now": {uuid.New(), "w", now, now},
		"lease beyond an hour": {uuid.New(), "w", now, now.Add(2 * time.Hour)}, "long worker": {uuid.New(), strings.Repeat("w", 65), now, now.Add(time.Minute)},
	} {
		if _, err := sc.Exec(ctxBG, `SELECT * FROM ops.claim_job_by_id($1, $2, $3, $4)`, args...); err == nil || !strings.Contains(err.Error(), "22023") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
