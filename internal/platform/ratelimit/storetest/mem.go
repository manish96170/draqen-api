package storetest

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

const maxReceipts = 100_000

type usageID struct {
	ws             [16]byte
	hour           time.Time
	kind, endpoint string
	cred           [16]byte
}

type state struct {
	mu       sync.Mutex
	clk      clock.Clock
	lvl      map[ratelimit.BucketKey]ratelimit.Merged
	usage    map[usageID]ratelimit.UsageRow
	receipts map[string]bool
	order    []string
	lostAck  bool
}

// Mem is the reference ratelimit.Store: leaky-bucket merge on its own clock (never refilling twice when the clock steps back), receipts per
// batch id (bounded, FIFO) and the hourly usage upsert. Handles from Reopen share the state like two clients of one database.
type Mem struct{ s *state }

var _ ratelimit.Store = Mem{}

func NewMem(clk clock.Clock) Mem {
	return Mem{&state{clk: clk, lvl: map[ratelimit.BucketKey]ratelimit.Merged{}, usage: map[usageID]ratelimit.UsageRow{}, receipts: map[string]bool{}}}
}

// Reopen returns a new handle to the same backing state.
func (m Mem) Reopen() ratelimit.Store { return Mem{m.s} }

// LoseNextAck makes the next write commit and then report an error, as a dropped connection after COMMIT does.
func (m Mem) LoseNextAck() { m.s.mu.Lock(); m.s.lostAck = true; m.s.mu.Unlock() }

func (s *state) receipt(id string) bool {
	if s.receipts[id] {
		return true
	}
	s.receipts[id] = true
	s.order = append(s.order, id)
	if len(s.order) > maxReceipts {
		delete(s.receipts, s.order[0])
		s.order = s.order[1:]
	}
	return false
}

func (s *state) ack() error {
	if s.lostAck {
		s.lostAck = false
		return errors.New("storetest: connection lost after commit")
	}
	return nil
}

func (m Mem) Merge(_ context.Context, ds []ratelimit.Delta) ([]ratelimit.Merged, error) {
	s := m.s
	s.mu.Lock()
	defer s.mu.Unlock()
	now, out := s.clk.Now(), make([]ratelimit.Merged, 0, len(ds))
	for i, d := range ds {
		if bad(d.Cost) || !(d.Capacity > 0) || math.IsInf(d.Capacity, 0) {
			return nil, errors.New("storetest: cost or capacity out of range")
		}
		cur := s.lvl[d.Key]
		level, at := cur.Level, now
		if !cur.At.IsZero() {
			level = math.Max(0, level-d.Capacity/3600*math.Max(0, now.Sub(cur.At).Seconds()))
			if cur.At.After(now) {
				at = cur.At
			}
		}
		if d.Batch != "" && s.receipt("m|"+d.Batch+"|"+string(rune(i))+"|"+string(d.Key.Kind)+"|"+d.Key.ID+"|"+d.Key.Dim+"|"+d.Key.Workspace.String()) {
			d.Cost = 0
		}
		cur = ratelimit.Merged{Key: d.Key, Level: math.Max(0, level+d.Cost), At: at}
		s.lvl[d.Key] = cur
		out = append(out, cur)
	}
	if len(ds) > 0 && ds[0].Batch != "" {
		if err := s.ack(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func bad(f float64) bool { return math.IsNaN(f) || math.IsInf(f, 0) }

func (m Mem) AddUsage(_ context.Context, rows []ratelimit.UsageRow) error {
	s := m.s
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, r := range rows {
		if r.Batch != "" && s.receipt("u|"+r.Batch+"|"+string(rune(i))) {
			continue
		}
		k := usageID{r.Workspace, r.Hour.UTC().Truncate(time.Hour), r.CredKind, r.Endpoint, r.CredID}
		cur := s.usage[k]
		if cur.Workspace == [16]byte{} {
			cur = ratelimit.UsageRow{Workspace: r.Workspace, Hour: k.hour, CredKind: r.CredKind, CredID: r.CredID, UserID: r.UserID, Endpoint: r.Endpoint}
		}
		cur.Requests += r.Requests
		cur.Cost += r.Cost
		cur.MaxCost = max(cur.MaxCost, r.MaxCost)
		cur.Throttled += r.Throttled
		cur.Errors += r.Errors
		s.usage[k] = cur
	}
	return s.ack()
}

// Rows returns the stored api_usage_hourly rows (an inspector, not part of ratelimit.Store).
func (m Mem) Rows() []ratelimit.UsageRow {
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	out := make([]ratelimit.UsageRow, 0, len(m.s.usage))
	for _, r := range m.s.usage {
		out = append(out, r)
	}
	return out
}
