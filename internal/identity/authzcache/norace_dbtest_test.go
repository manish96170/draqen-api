//go:build dbtest && !race

package authzcache_test

import "time"

const coldBudget = 40 * time.Millisecond
