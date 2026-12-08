package db

import (
	"fmt"
	"strings"
)

// LibpqVars are the documented libpq environment variables. CheckPGEnv refuses the whole PG prefix; this list lets a caller that only has a
// lookup function (no way to enumerate) refuse every one of them by name.
var LibpqVars = []string{"PGHOST", "PGHOSTADDR", "PGPORT", "PGDATABASE", "PGUSER", "PGPASSWORD", "PGPASSFILE", "PGREQUIREAUTH", "PGCHANNELBINDING",
	"PGSERVICE", "PGSERVICEFILE", "PGOPTIONS", "PGAPPNAME", "PGSSLMODE", "PGREQUIRESSL", "PGSSLCOMPRESSION", "PGSSLCERT", "PGSSLKEY",
	"PGSSLROOTCERT", "PGSSLCRL", "PGSSLCRLDIR", "PGSSLSNI", "PGREQUIREPEER", "PGSSLMINPROTOCOLVERSION", "PGSSLMAXPROTOCOLVERSION",
	"PGMINPROTOCOLVERSION", "PGMAXPROTOCOLVERSION", "PGGSSENCMODE", "PGKRBSRVNAME", "PGGSSLIB", "PGCONNECT_TIMEOUT", "PGCLIENTENCODING",
	"PGTARGETSESSIONATTRS", "PGLOADBALANCEHOSTS", "PGSSLCERTMODE", "PGSSLPASSWORD", "PGTZ", "PGDATESTYLE", "PGGEQO", "PGSYSCONFDIR",
	"PGLOCALEDIR", "PGOAUTHCAFILE"}

// CheckLibpqLookup names the libpq variables a lookup returns (values are never printed).
func CheckLibpqLookup(lookup func(string) (string, bool)) error {
	var set []string
	for _, k := range LibpqVars {
		if _, ok := lookup(k); ok {
			set = append(set, k)
		}
	}
	if len(set) > 0 {
		return fmt.Errorf("db: %s must not be set: a runtime role takes everything from its DSN, never from the libpq environment", strings.Join(set, ", "))
	}
	return nil
}
