//go:build dbtest

package teams_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/config/teams"
)

// A reserved row of a purged team (QB-4, held) blocks create and key change; the answer is the same ErrKeyTaken as for a live team.
func TestReservedKeyRefused(t *testing.T) {
	r := newRig(t, "rs")
	a := r.mustCreate(t, "RSA", false, nil)
	r.owner(t, `INSERT INTO team_key_aliases (id, workspace_id, team_id, reserved_only, purged_at, key) VALUES (gen_random_uuid(), '`+r.ws.String()+`', NULL, true, now(), 'GONE')`)
	_, err := r.create(t, r.adm, teams.CreateInput{Key: "gone", Name: "x"})
	is(t, err, teams.ErrKeyTaken)
	k := "GONE"
	_, err = r.update(r.adm, a.ID, teams.UpdateInput{ExpectedVersion: 1, Key: &k})
	is(t, err, teams.ErrKeyTaken)
}
