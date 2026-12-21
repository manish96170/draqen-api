//go:build dbtest

package category_test

import (
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/kb/category"
)

// An update that supplies the audience the category already has changes no guarded value, so it does not wait for the workspace guard lock.
func TestUpdateWithTheUnchangedAudienceTakesNoWorkspaceLock(t *testing.T) {
	l := newLockRig(t, "unchanged-audience")
	r, ws := l.r, l.ws
	c := r.create(t, ws, "Same", nil)
	l.exec(t, l.owner, `BEGIN`)
	l.exec(t, l.owner, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "kbguard:"+ws.String())
	done := make(chan error, 1)
	same, name := c.Audience, "Renamed"
	go func() {
		_, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: c.ID, ExpectedVersion: 1, Name: &name, Audience: &same})
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("an update with the unchanged audience waited for the workspace guard lock")
	}
	l.exec(t, l.owner, `COMMIT`)
}
