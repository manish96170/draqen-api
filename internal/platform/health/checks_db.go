package health

import (
	"context"
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ComponentDB is the component name of the database check.
const ComponentDB = "db"

var errDBDown = errors.New("health: database not reachable")

// DBCheck is the database check: one round trip through db.Prober (which never returns an error or a DSN).
func DBCheck(p db.Prober) Check {
	return func(ctx context.Context) error {
		if !p.Probe(ctx).Reachable {
			return errDBDown
		}
		return nil
	}
}

// SchemaVersion is the highest applied migration version across modules, 0 when unknown (an unreachable database or no rows).
func SchemaVersion(st db.Status) int64 {
	var max int64
	for _, v := range st.MigrationHead {
		var n int64
		for _, c := range v {
			if c < '0' || c > '9' {
				n = 0
				break
			}
			n = n*10 + int64(c-'0')
		}
		if n > max {
			max = n
		}
	}
	return max
}
