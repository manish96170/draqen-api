package db

import (
	"crypto/tls"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// environ is the process environment; a test replaces it.
var environ = os.Environ

// CheckPGEnv refuses any variable whose name starts with PG (names only, never values): pgx reads the libpq environment for the host, port,
// database, user, password, TLS and authentication settings a DSN leaves out, so a runtime process must not have any.
func CheckPGEnv(env []string) error {
	var names []string
	for _, kv := range env {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "PG") {
			names = append(names, name)
		}
	}
	if len(names) > 0 {
		return fmt.Errorf("db: %s must not be set: a runtime role takes everything from its DSN, never from the libpq environment", strings.Join(names, ", "))
	}
	return nil
}

// runtimeDSN is the check that runs before pgx parses a runtime DSN, when pgx could still read the libpq environment or a home directory: the
// environment has no PG variable, and the DSN states its own host, database, user and password. The migrate role (nil result) keeps its own
// handling.
func runtimeDSN(dsn string, r Role) (explicit, error) {
	if r == RoleMigrate {
		return nil, nil
	}
	if err := CheckPGEnv(environ()); err != nil {
		return nil, err
	}
	e, err := parseExplicit(dsn)
	if err == nil {
		err = requireExplicit(e, r)
	}
	return e, err
}

// requireExplicit: the DSN itself must carry host, database, user and a non-empty password; the port may default to 5432.
func requireExplicit(e explicit, r Role) error {
	for _, k := range []string{"host", "dbname", "user", "password"} {
		if e[k] == "" {
			return fmt.Errorf("db: %s DSN must carry %s itself (no ambient default)", r, k)
		}
	}
	if strings.Contains(e["host"], ",") || strings.Contains(e["port"], ",") {
		return fmt.Errorf("db: %s DSN must name one host", r)
	}
	if e["port"] == "" {
		e["port"] = "5432"
	}
	if n, err := strconv.ParseUint(e["port"], 10, 16); err != nil || n == 0 {
		return fmt.Errorf("db: %s DSN port is invalid", r)
	}
	return nil
}

// verifyParsed compares what pgx produced with what the DSN stated and removes every other source of authentication: no host, port,
// database, user or password may differ, no client certificate may be presented, no trust root may come from a home directory, and only
// application_name may be a runtime parameter.
func verifyParsed(e explicit, pc *pgxpool.Config, r Role) error {
	cc := pc.ConnConfig
	cc.SSLCertMode = "disable" // never present ~/.postgresql/postgresql.crt (loaded lazily at connect time)
	port := strconv.Itoa(int(cc.Port))
	if cc.Host != e["host"] || port != e["port"] || cc.Database != e["dbname"] || cc.User != e["user"] || cc.Password != e["password"] {
		return fmt.Errorf("db: %s DSN was changed by an ambient setting (host, port, database, user or password differ from the DSN)", r)
	}
	for _, fb := range cc.Fallbacks {
		if fb.Host != e["host"] || strconv.Itoa(int(fb.Port)) != e["port"] {
			return fmt.Errorf("db: %s DSN has a fallback host that the DSN does not name", r)
		}
	}
	if err := checkTLSAmbient(e, pc, r); err != nil {
		return err
	}
	for k := range cc.RuntimeParams {
		if k != "application_name" {
			return fmt.Errorf("db: %s DSN produced runtime parameter %q", r, k)
		}
	}
	return nil
}

func checkTLSAmbient(e explicit, pc *pgxpool.Config, r Role) error {
	cc := pc.ConnConfig
	cfgs := []*tls.Config{cc.TLSConfig}
	for _, fb := range cc.Fallbacks {
		cfgs = append(cfgs, fb.TLSConfig)
	}
	for _, c := range cfgs {
		if c == nil {
			continue
		}
		if len(c.Certificates) > 0 || c.GetClientCertificate != nil {
			return fmt.Errorf("db: %s DSN carries a client certificate", r)
		}
		if c.RootCAs != nil && e["sslrootcert"] == "" {
			return fmt.Errorf("db: %s DSN would trust a root certificate it does not name", r)
		}
	}
	return nil
}
