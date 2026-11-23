package events

import (
	"context"
	"errors"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"strings"
	"testing"
	"time"
)

type reviewGateDB struct {
	db.DB
	entered, proceed, finished chan struct{}
	delegate                   *fakeDB
}

func (d *reviewGateDB) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	if d.finished != nil {
		defer close(d.finished)
	}
	close(d.entered)
	<-d.proceed
	if d.delegate == nil {
		return errors.New("failed")
	}
	return d.delegate.WithTx(ctx, o, fn)
}

type reviewErrorDB struct{ db.DB }

func (*reviewErrorDB) WithTx(context.Context, db.TxOptions, func(context.Context, db.Tx) error) error {
	return errors.New("marker-foreign-detail")
}

func TestDetachedReviewForeignErrorLeaks(t *testing.T) {
	resetDedupe(t)
	err := EmitDetached(ctxFor(ws1, deps()), &reviewErrorDB{}, evt("issue.created", newID()))
	if strings.Contains(err.Error(), "marker-foreign-detail") {
		t.Fatal("foreign detail present in returned error")
	}
}

func TestDetachedReviewPendingFailure(t *testing.T) {
	resetDedupe(t)
	g := &reviewGateDB{entered: make(chan struct{}), proceed: make(chan struct{})}
	ctx, e := ctxFor(ws1, deps()), evt("issue.created", newID())
	first := make(chan error, 1)
	go func() { first <- EmitDetached(ctx, g, e) }()
	<-g.entered
	secondCh, f := make(chan error, 1), &fakeDB{}
	go func() { secondCh <- EmitDetached(ctx, f, e) }()
	time.Sleep(50 * time.Millisecond)
	close(g.proceed)
	err, second := <-first, <-secondCh
	if err == nil || second != nil || f.calls != 1 {
		t.Fatalf("waiter must retry after first failure and store once: first=%v second=%v calls=%d", err, second, f.calls)
	}
}

func TestDetachedReviewDedupeBypassesValidation(t *testing.T) {
	resetDedupe(t)
	e := evt("role.published", newID())
	e.Audit = &AuditRow{Level: "security"}
	ctx := ctxFor(ws1, deps())
	f := &fakeDB{}
	if err := EmitDetached(ctx, f, e); err != nil {
		t.Fatal(err)
	}
	e.Audit = nil
	if err := EmitDetached(ctx, f, e); err == nil {
		t.Fatal("invalid audit-required event accepted as duplicate")
	}
}
