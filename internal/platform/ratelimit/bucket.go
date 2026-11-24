package ratelimit

import (
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

var esc = strings.NewReplacer("%", "%25", ":", "%3A")

// local is the in-process map key. A workspace bucket is keyed by tenantcache.Key, so a bucket of workspace B can never be read for
// workspace A; a bucket without a workspace (unauthenticated IP, instance realm) uses the "g:" scope, which never equals a "t:" key.
func (k BucketKey) local() string {
	if k.Workspace == uuid.Nil {
		return "g:" + esc.Replace(string(k.Kind)) + ":" + esc.Replace(k.ID) + ":" + esc.Replace(k.Dim)
	}
	return tenantcache.Key(k.Workspace, "ratelimit", string(k.Kind), k.ID, k.Dim)
}

// bucket is one instance's view of a leaky bucket: level' = max(0, level - capacity/3600 x dt) + cost (06 13.8).
type bucket struct {
	key       BucketKey
	level     float64
	at        time.Time
	cap       float64
	pending   float64 // cost added locally and not yet merged
	persisted bool
}

func (b *bucket) leaked(now time.Time, capacity float64) float64 {
	dt := now.Sub(b.at).Seconds()
	if dt < 0 {
		dt = 0
	}
	return math.Max(0, b.level-capacity/3600*dt)
}

func leakPerSecond(capacity float64) float64 { return capacity / 3600 }

func resetMS(now time.Time, level, capacity float64) int64 {
	if level <= 0 || capacity <= 0 {
		return now.UnixMilli()
	}
	return now.UnixMilli() + int64(math.Ceil(level/leakPerSecond(capacity)*1000))
}

func retryAfter(over, capacity float64) time.Duration {
	s := math.Ceil(over / leakPerSecond(capacity))
	if math.IsNaN(s) || s < 1 {
		s = 1
	}
	return time.Duration(s) * time.Second
}
