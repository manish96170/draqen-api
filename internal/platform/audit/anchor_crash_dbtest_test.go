//go:build dbtest

package audit_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// crashStore injects the two crash points of an anchor write: before the object exists, and after it exists but before the receipt is recorded.
type crashStore struct {
	objectstore.Store
	before, after bool
	puts          int
}

var errCrash = errors.New("injected crash")

func (c *crashStore) Put(ctx context.Context, b objectstore.Bucket, key string, rd io.Reader, o objectstore.PutOpts) (objectstore.Info, error) {
	if c.before {
		return objectstore.Info{}, errCrash
	}
	c.puts++
	info, err := c.Store.Put(ctx, b, key, rd, o)
	if err == nil && c.after {
		return objectstore.Info{}, errCrash
	}
	return info, err
}

func (r *rig) anchorStatus(t *testing.T, ws uuid.UUID) string {
	t.Helper()
	var s []string
	rows, err := r.e.admin.Query(context.Background(), `SELECT status FROM audit_anchors WHERE workspace_id=$1 ORDER BY seq_to`, ws)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var x string
		_ = rows.Scan(&x)
		s = append(s, x)
	}
	return strings.Join(s, ",")
}

// Sealed rows with no anchor (a crash between seal and anchor) are anchored by the next run; a crash before the object exists leaves a pending row
// that the retry finishes with the same key; a crash after the object exists is finished by the conditional put's conflict with its own bytes.
func TestCrashBetweenSealAndAnchorAndInsideAnchor(t *testing.T) {
	for _, point := range []string{"seal-only", "before-put", "after-put"} {
		t.Run(point, func(t *testing.T) {
			r := newRig(t)
			ws := uuid.New()
			r.seal(t, ws, 4)
			cs := &crashStore{Store: r.store, before: point == "before-put", after: point == "after-put"}
			if point != "seal-only" {
				if _, err := r.anchorer(t, cs, 0).AnchorWorkspace(context.Background(), ws); !errors.Is(err, errCrash) {
					t.Fatalf("want the injected crash: %v", err)
				}
				if got := r.anchorStatus(t, ws); got != "pending" {
					t.Fatalf("status after crash %q", got)
				}
			}
			a := r.anchorer(t, r.store, 0)
			if wrote, err := a.AnchorWorkspace(context.Background(), ws); err != nil || !wrote {
				t.Fatalf("recovery: wrote=%v err=%v", wrote, err)
			}
			if got := r.anchorStatus(t, ws); got != "written" {
				t.Fatalf("status %q", got)
			}
			list, _, _ := r.store.List(context.Background(), objectstore.Audit, "anchors/"+ws.String()+"/", "", 10)
			if len(list) != 1 {
				t.Fatalf("%d objects", len(list))
			}
			verifyOK(t, r.e, ws, audit.Verifier{Store: r.store, CheckHead: true})
		})
	}
}

// A different body already stored under the key is a conflict: the anchor is failed, nothing is overwritten, and no later anchor is made.
func TestPlantedObjectBlocksTheAnchor(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	r.seal(t, ws, 2)
	key := fmt.Sprintf("anchors/%s/2026/12/03/10.json", ws)
	if _, err := r.store.Put(context.Background(), objectstore.Audit, key, strings.NewReader("planted"), objectstore.PutOpts{}); err != nil {
		t.Fatal(err)
	}
	a := r.anchorer(t, r.store, 0)
	if _, err := a.AnchorWorkspace(context.Background(), ws); !errors.Is(err, audit.ErrAnchorConflict) {
		t.Fatalf("got %v", err)
	}
	if string(r.body(t, key)) != "planted" || r.anchorStatus(t, ws) != "failed" {
		t.Fatalf("object %q status %q", r.body(t, key), r.anchorStatus(t, ws))
	}
	r.seal(t, ws, 1)
	r.clk.Advance(time.Hour)
	if _, err := a.AnchorWorkspace(context.Background(), ws); !errors.Is(err, audit.ErrAnchorConflict) || r.anchorStatus(t, ws) != "failed" {
		t.Fatalf("a failed anchor must block the workspace: %v %q", err, r.anchorStatus(t, ws))
	}
}

// Eight anchorers on one workspace write one row and one object.
func TestParallelAnchorersWriteOnce(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	r.seal(t, ws, 6)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		a := r.anchorer(t, r.store, audit.MinRetention)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := a.AnchorWorkspace(context.Background(), ws); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if n := r.e.count(t, `SELECT count(*) FROM audit_anchors WHERE workspace_id=$1 AND status='written'`, ws); n != 1 {
		t.Fatalf("%d anchors", n)
	}
	verifyOK(t, r.e, ws, audit.Verifier{Store: r.store, CheckHead: true})
}

// A store without object lock cannot honour a positive retention: the anchor stays pending and the error is returned (fail closed).
func TestRetentionWithoutObjectLockFailsClosed(t *testing.T) {
	r := newRig(t)
	ws := uuid.New()
	r.seal(t, ws, 2)
	st, err := objectstore.NewFake(r.clk, ports.NewCaps([]ports.Cap{objectstore.CapConditionalPut}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.anchorer(t, st, audit.MinRetention).AnchorWorkspace(context.Background(), ws); err == nil || r.anchorStatus(t, ws) != "pending" {
		t.Fatalf("err=%v status=%q", err, r.anchorStatus(t, ws))
	}
}
