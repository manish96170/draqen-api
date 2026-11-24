package usage

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// Row is one usage_counters row to merge (06 13.7). Kind counter adds Value; kind gauge sets it.
type Row struct {
	Workspace uuid.UUID
	Metric    string
	Period    time.Time // first day of the month, UTC
	Dimension string
	Kind      string
	Value     int64
	// Batch identifies one flush attempt (UNAPPROVED additive field, U18 B05). A retry after a failed or ambiguous commit resends the
	// same rows under the same Batch, so a Sink that already applied it must not apply it again.
	Batch string
}

// Sink is the usage_counters store. Upsert runs ONE multi-row statement in its own transaction (rows arrive sorted by primary key,
// never together with lock-order steps 3 to 8); Total reads the stored value, Dimension "*" meaning the sum over all dimensions.
type Sink interface {
	Upsert(ctx context.Context, rows []Row) error
	Total(ctx context.Context, ws uuid.UUID, period time.Time, metric, dimension string) (int64, error)
}

// appliedSink is implemented by a Sink that can tell whether a Batch was already applied for a workspace (receipt lookup).
type appliedSink interface {
	Applied(ctx context.Context, ws uuid.UUID, batch string) (bool, error)
}

// Flush writes the buffered rows. It is called at the end of every invocation, on the size and time triggers and on shutdown;
// concurrent calls queue behind each other. A failed upsert keeps the failed rows (resent first, under the same Batch) and every later
// increment buffered in order (bounded) for the next attempt.
func (m *Buffered) Flush(ctx context.Context) error {
	m.flushMu.Lock()
	defer m.flushMu.Unlock()
	if err := m.resolveLocked(ctx); err != nil {
		return err
	}
	rows := m.buf.drain()
	if len(rows) == 0 {
		m.th.retry(ctx)
		return nil
	}
	id := ids.New().String()
	for i := range rows {
		rows[i].Batch = id
	}
	if err := m.upsert(ctx, rows); err != nil {
		m.failed = rows
		m.unresolved.Store(true)
		return err
	}
	m.th.evaluate(ctx, rows)
	return nil
}

// resolveLocked resends the failed attempt (flushMu held): the database either applies it or recognises its Batch, so it counts once.
func (m *Buffered) resolveLocked(ctx context.Context) error {
	if m.failed == nil {
		return nil
	}
	if err := m.upsert(ctx, m.failed); err != nil {
		if !errors.Is(err, ErrBatchExpired) {
			return err
		}
		// The receipt that would recognise this batch may be purged: counting it again would double count, so it is discarded, loudly.
		m.count(ctx, "usage_batch_expired", float64(len(m.failed)))
		m.buf.done(true)
		m.reads.clear()
		m.flushGen.Add(1)
		m.failed = nil
		m.unresolved.Store(false)
		return nil
	}
	rows := m.failed
	m.failed = nil
	m.unresolved.Store(false)
	m.th.evaluate(ctx, rows)
	return nil
}

// reconcile tells a reader whether the failed attempt's increments for ws are already in the stored total (the commit succeeded but its
// acknowledgement was lost), in which case the in-flight copy must not be added again. A Sink that cannot be asked keeps the conservative
// reading (stored plus in flight); an error is returned so the read fails closed.
func (m *Buffered) reconcile(ctx context.Context, ws uuid.UUID) (bool, error) {
	m.flushMu.Lock()
	var batch string
	for _, r := range m.failed {
		if r.Workspace == ws {
			batch = r.Batch
			break
		}
	}
	m.flushMu.Unlock()
	a, ok := m.d.Sink.(appliedSink)
	if batch == "" || !ok {
		return false, nil
	}
	applied, err := a.Applied(ctx, ws, batch)
	if err == nil && applied {
		m.reads.clear() // a total cached before the commit does not contain it
	}
	return applied, err
}

// upsert sends rows; the cells stay in flight (visible to Used, counted against the bound) until it succeeds.
func (m *Buffered) upsert(ctx context.Context, rows []Row) error {
	if m.th.inTx {
		specs, err := m.crossSpecs(ctx, rows)
		if err != nil {
			m.count(ctx, "usage_flush_failed", 1)
			return err
		}
		ctx = context.WithValue(ctx, specsKey{}, specs)
	}
	if err := m.d.Sink.Upsert(ctx, rows); err != nil {
		m.count(ctx, "usage_flush_failed", 1)
		return err
	}
	m.buf.done(true)
	m.reads.clear()
	m.flushGen.Add(1)
	m.count(ctx, "usage_flush_rows", float64(len(rows)))
	return nil
}

func (m *Buffered) count(ctx context.Context, name string, v float64) {
	if !isNil(m.d.Metrics) {
		m.d.Metrics.Count(ctx, name, v, obs.Dim{Key: "area", Value: "usage"})
	}
}

// Start runs the size and time triggers in one goroutine; Close stops it and flushes. Start is idempotent per Buffered.
func (m *Buffered) Start() {
	m.once.Do(func() {
		t := m.d.NewTicker(m.d.FlushEvery)
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			defer t.Stop()
			for {
				select {
				case <-t.C():
				case <-m.kick:
				case <-m.stop:
					return
				}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				_ = m.Flush(ctx)
				cancel()
			}
		}()
	})
}

// Close stops the loop, waits for it and flushes what is left with ctx (shutdown flush).
func (m *Buffered) Close(ctx context.Context) error {
	m.closed.Store(true)
	m.stopOnce.Do(func() { close(m.stop) })
	m.wg.Wait()
	return m.Flush(ctx)
}
