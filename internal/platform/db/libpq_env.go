package db

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// LibpqCredentialKeys are the libpq environment variables through which pgx could take a login, a password, a service or a certificate that
// the DSN does not carry. A runtime role (app, system, auth) must get every one of these from its DSN, so none of them may be set.
var LibpqCredentialKeys = []string{"PGUSER", "PGPASSWORD", "PGPASSFILE", "PGSERVICE", "PGSERVICEFILE", "PGSSLPASSWORD", "PGSSLCERT", "PGSSLKEY",
	"PGSSLROOTCERT", "PGOPTIONS"}

// envLookup is the process environment; a test replaces it.
var envLookup = os.LookupEnv

// CheckLibpqEnv names (never prints values of) the libpq credential variables present in lookup.
func CheckLibpqEnv(lookup func(string) (string, bool)) error {
	var set []string
	for _, k := range LibpqCredentialKeys {
		if v, ok := lookup(k); ok && v != "" {
			set = append(set, k)
		}
	}
	if len(set) > 0 {
		return fmt.Errorf("db: %s must not be set for a runtime role: the DSN carries its own credentials", strings.Join(set, ", "))
	}
	return nil
}

var (
	kwUser     = regexp.MustCompile(`(?i)(^|\s)user\s*=\s*[^\s=]`)
	kwPassword = regexp.MustCompile(`(?i)(^|\s)password\s*=\s*[^\s=]`)
	kwService  = regexp.MustCompile(`(?i)(^|[\s?&])(service|passfile|servicefile)\s*=`)
)

// dsnFields reports whether the DSN text itself carries a user and a password, or names a service or passfile.
func dsnFields(dsn string) (user, password, indirect bool) {
	indirect = kwService.MatchString(dsn)
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			return false, false, indirect
		}
		q := u.Query()
		_, hasPw := u.User.Password()
		return u.User.Username() != "" || q.Get("user") != "", hasPw || q.Get("password") != "", indirect
	}
	return kwUser.MatchString(dsn), kwPassword.MatchString(dsn), indirect
}

// checkOwnCredentials makes a runtime DSN self-contained: the DSN must name its user, and a password the parser found must have come from
// the DSN (not from ~/.pgpass, a passfile or a service file). CheckLibpqEnv covers the environment.
func checkOwnCredentials(dsn string, cc *pgconn.Config, r Role) error {
	user, password, indirect := dsnFields(dsn)
	switch {
	case indirect:
		return fmt.Errorf("db: %s DSN must not use service, servicefile or passfile", r)
	case !user:
		return fmt.Errorf("db: %s DSN must name its user", r)
	case cc.Password != "" && !password:
		return errors.New("db: " + string(r) + " password does not come from the DSN")
	}
	return nil
}
