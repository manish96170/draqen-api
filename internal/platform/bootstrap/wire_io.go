package bootstrap

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/events/eventqueue"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

const metricsNamespace = "Draqen"

func newObs(o Options, st Settings) (*obs.Core, obs.Metrics) {
	out := o.Out
	if out == nil {
		out = os.Stdout
	}
	lvl := func() obs.Level { return st.ObsLevel }
	cfg := obs.Config{Out: out, Release: st.Release, Stage: st.Stage, Level: lvl, Clock: o.Clock}
	core := obs.NewCore(cfg)
	return core, obs.NewEMF(obs.EMFConfig{Namespace: metricsNamespace, Out: out, Level: lvl, Clock: o.Clock})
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
	w.a.Queue = queue.NewPostgres(w.a.DB, w.a.Clock, queue.PGOpts{})
	return nil
}

// events builds the relay. It needs the system pool, so the api profile gets a Relay that refuses to run. The process-wide events.Configure
// and obs.Configure write package variables and the tenantctx lint allows that from main and init only, so the binary's main calls them
// (F00-U24) with the catalogue and config it passes in Options.
func (w *wiring) events(context.Context) error {
	if !w.hasSys {
		w.a.Events = noRelay{}
		return nil
	}
	pub := w.o.RelayPublisher
	if pub == nil {
		p, err := eventqueue.NewTxPublisher(w.a.Queue)
		if err != nil {
			return err
		}
		pub = p
	}
	r, err := events.NewRelay(events.RelayConfig{DB: w.a.DB, Publisher: pub, Clock: w.a.Clock, Metrics: w.a.Obs})
	w.a.Events = r
	return err
}

func (w *wiring) usage(context.Context) error {
	sink, err := usage.NewPgSink(w.a.DB, usage.WithCrossings(events.Deps{Catalogue: w.o.Catalogue, Store: w.o.Objects, Metrics: w.a.Obs}))
	if err != nil {
		return err
	}
	m, err := usage.New(usage.Deps{Sink: sink, Clock: w.a.Clock, Limits: w.a.Entitlements, Metrics: w.a.Obs})
	if err != nil {
		return err
	}
	w.a.Usage = m
	w.a.closers = append(w.a.closers, m.Close)
	return nil
}

// ErrNoRelay: the profile holds no draqen_system pool, so it cannot run the outbox relay.
var ErrNoRelay = errors.New("bootstrap: the outbox relay needs the system pool, which this profile does not hold")

type noRelay struct{}

func (noRelay) Run(context.Context) error                         { return ErrNoRelay }
func (noRelay) Sweep(context.Context, time.Duration) (int, error) { return 0, ErrNoRelay }
func (noRelay) Kick()                                             {}
