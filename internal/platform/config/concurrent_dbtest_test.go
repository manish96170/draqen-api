//go:build dbtest

package config_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Open reads the live snapshot and the live version: while a publish holds the epoch row, Open waits, so the draft it creates starts from what the
// publish committed (a draft based on the old snapshot with the new version number would publish over it).
func TestOpenWaitsForAConcurrentPublish(t *testing.T) {
	r := newRig(t, nil)
	r.dom.entered, r.dom.hold = make(chan struct{}), make(chan struct{})
	pub := make(chan error, 1)
	go func() {
		pub <- r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
			_, err := r.eng.DirectPublish(ctx, tx, subj, json.RawMessage(`{"v":1}`), admin)
			return err
		})
	}()
	<-r.dom.entered // the publish holds the epoch row and has written version 1
	opened := make(chan config.Draft, 1)
	go func() {
		_ = r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
			d, err := r.eng.Open(ctx, tx, subj, admin)
			opened <- d
			return err
		})
	}()
	select {
	case <-opened:
		t.Fatal("Open ran while a publish held the epoch row")
	case <-time.After(500 * time.Millisecond):
	}
	close(r.dom.hold)
	if err := <-pub; err != nil {
		t.Fatal(err)
	}
	d := <-opened
	if d.BaseVersion != 1 || !jsonEq(d.Document, `{"v":1}`) {
		t.Errorf("draft opened during a publish: base %d, document %s", d.BaseVersion, d.Document)
	}
}

// Draft-first and epoch-first callers never deadlock: many subjects open, save and publish while others direct-publish.
func TestConcurrentPublishesDoNotDeadlock(t *testing.T) {
	r := newRig(t, nil)
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for i := 0; i < 8; i++ {
		s := config.Subject{Domain: "workflow", ID: uuid.New()}
		wg.Add(2)
		go func() {
			defer wg.Done()
			errs <- r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
				d, err := r.eng.Open(ctx, tx, s, admin)
				if err == nil {
					d, err = r.eng.Save(ctx, tx, d.ID, json.RawMessage(`{"a":1}`), d.Version, admin)
				}
				if err == nil {
					_, err = r.eng.Publish(ctx, tx, d.ID, "", admin)
				}
				return err
			})
		}()
		go func(i int) {
			defer wg.Done()
			errs <- r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
				_, err := r.eng.DirectPublish(ctx, tx, config.Subject{Domain: "workflow", ID: uuid.New()}, json.RawMessage(fmt.Sprintf(`{"i":%d}`, i)), admin)
				return err
			})
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	if got := r.scalar(t, wsA, `SELECT count(*)::text FROM config_versions`); got != "16" {
		t.Errorf("versions %s, want 16", got)
	}
}
