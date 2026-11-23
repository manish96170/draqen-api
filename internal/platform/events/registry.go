package events

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var errBadTx = errors.New("events: transaction value cannot key a Unit (nil or not comparable)")

const (
	staleAfter  = 30 * time.Minute
	sweepAbove  = 256
	registryCap = 1 << 16
)

var reg = struct {
	sync.Mutex
	m map[db.Tx]regEntry
}{m: map[db.Tx]regEntry{}}

type regEntry struct {
	u  *Unit
	at time.Time
}

func comparable(tx db.Tx) bool { return tx != nil && reflect.TypeOf(tx).Comparable() }

// register stores u for tx; entries of finished transactions leave on commit, and an entry older than staleAfter (a rolled-back
// transaction never calls back) is swept once the table grows.
func register(tx db.Tx, u *Unit, now time.Time) {
	reg.Lock()
	defer reg.Unlock()
	if len(reg.m) >= sweepAbove {
		for k, e := range reg.m {
			if now.Sub(e.at) > staleAfter || len(reg.m) >= registryCap {
				delete(reg.m, k)
			}
		}
	}
	reg.m[tx] = regEntry{u, now}
	tx.OnCommit(func(context.Context) { reg.Lock(); delete(reg.m, tx); reg.Unlock() })
}
