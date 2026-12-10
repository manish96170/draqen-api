//go:build dbtest && race

package authzcache_test

import "time"

// The race detector slows the build several times over; the 40 ms acceptance is measured without it (make test-db runs with -race, so this
// keeps a regression gate of ten times the budget there).
const coldBudget = 400 * time.Millisecond
