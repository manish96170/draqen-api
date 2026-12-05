package bootstrap

import (
	"context"
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// ErrPublishOutsideTx and ErrNoSubscribe: the Postgres queue of a profile without the system pool.
var (
	ErrPublishOutsideTx = errors.New("bootstrap: this profile has no system pool, so the Postgres queue can only publish inside a db.WithTx callback")
	ErrNoSubscribe      = errors.New("bootstrap: this profile has no system pool and cannot subscribe to the Postgres queue")
)

// txOnlyQueue is the Postgres queue of the api (and a system-less test) profile. PG.Publish outside a transaction runs its activation gate
// in a System transaction, which these profiles cannot open (db.ErrNoSystemPool), so it would fail at the first call. Inside a callback the rows
// join the caller's transaction on the app pool and work; outside one, and Subscribe, fail here with a clear error instead.
type txOnlyQueue struct{ queue.Queue }

func (q txOnlyQueue) Publish(ctx context.Context, msgs ...queue.Message) error {
	if ti, ok := db.TxInfoFrom(ctx); !ok || ti.Q == nil {
		return ErrPublishOutsideTx
	}
	return q.Queue.Publish(ctx, msgs...)
}

func (txOnlyQueue) Subscribe(context.Context, string, queue.Handler, queue.SubOpts) error {
	return ErrNoSubscribe
}

func (w *wiring) queue(context.Context) error {
	w.a.Jobs = jobs.NewRegistry()
	if w.st.Queue == QueueSQS {
		urls := map[string]string{}
		for _, n := range w.o.QueueNames {
			if w.st.QueuePrefix != "" {
				urls[n] = w.st.QueuePrefix + "dq-" + w.st.Stage + "-" + n
			}
		}
		for n, u := range w.st.QueueURLs {
			urls[n] = u
		}
		w.a.Queue = queue.NewSQS(w.o.SQS, urls, w.a.Clock)
		return nil
	}
	pg := queue.NewPostgres(w.a.DB, w.a.Clock, queue.PGOpts{})
	if !w.hasSys {
		pg = txOnlyQueue{pg}
	}
	w.a.Queue = pg
	return nil
}
