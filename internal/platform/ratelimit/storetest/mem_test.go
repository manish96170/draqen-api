package storetest_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit/storetest"
)

func TestMemPassesConformance(t *testing.T) {
	storetest.Run(t, func(*testing.T) storetest.Env {
		clk := clock.Fake(storetest.T0)
		m := storetest.NewMem(clk)
		return storetest.Env{Store: m, Reopen: m.Reopen, SetNow: clk.Set, Lose: m.LoseNextAck, Rows: m.Rows}
	})
}
