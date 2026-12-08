package db

import (
	"crypto/tls"
	"crypto/x509"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func parsedGood(t *testing.T) (explicit, *pgxpool.Config) {
	t.Helper()
	e, err := parseExplicit(goodDSN)
	if err != nil || requireExplicit(e, RoleApp) != nil {
		t.Fatalf("%v", err)
	}
	pc, err := pgxpool.ParseConfig(goodDSN)
	if err != nil {
		t.Fatal(err)
	}
	return e, pc
}

func TestVerifyParsedRefusesEveryDeviationFromTheDSN(t *testing.T) {
	ambientHome(t, "5432")
	tamper := map[string]func(pc *pgxpool.Config){
		"host":     func(pc *pgxpool.Config) { pc.ConnConfig.Host = "evil.invalid" },
		"port":     func(pc *pgxpool.Config) { pc.ConnConfig.Port = 6543 },
		"database": func(pc *pgxpool.Config) { pc.ConnConfig.Database = "other" },
		"user":     func(pc *pgxpool.Config) { pc.ConnConfig.User = "owner" },
		"password": func(pc *pgxpool.Config) { pc.ConnConfig.Password = ambientPW },
		"fallback host": func(pc *pgxpool.Config) {
			pc.ConnConfig.Fallbacks = []*pgconn.FallbackConfig{{Host: "evil.invalid", Port: 5432}}
		},
		"fallback port": func(pc *pgxpool.Config) {
			pc.ConnConfig.Fallbacks = []*pgconn.FallbackConfig{{Host: "127.0.0.1", Port: 1}}
		},
		"certificate": func(pc *pgxpool.Config) { pc.ConnConfig.TLSConfig.Certificates = []tls.Certificate{{}} },
		"cert callback": func(pc *pgxpool.Config) {
			pc.ConnConfig.TLSConfig.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return nil, nil }
		},
		"fallback cert": func(pc *pgxpool.Config) {
			pc.ConnConfig.Fallbacks = []*pgconn.FallbackConfig{{Host: "127.0.0.1", Port: 5432, TLSConfig: &tls.Config{Certificates: []tls.Certificate{{}}}}}
		},
		"unnamed root":      func(pc *pgxpool.Config) { pc.ConnConfig.TLSConfig.RootCAs = x509.NewCertPool() },
		"runtime parameter": func(pc *pgxpool.Config) { pc.ConnConfig.RuntimeParams["search_path"] = "owner" },
	}
	e, pc := parsedGood(t)
	if err := verifyParsed(e, pc, RoleApp); err != nil || pc.ConnConfig.SSLCertMode != "disable" {
		t.Fatalf("the untouched config must pass and disable client certificates: %v", err)
	}
	for name, f := range tamper {
		e, pc := parsedGood(t)
		f(pc)
		if err := verifyParsed(e, pc, RoleApp); err == nil || strings.Contains(err.Error(), ambientPW) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRequireExplicitNeedsEveryAnchorInTheDSN(t *testing.T) {
	full := func() explicit {
		return explicit{"host": "h", "dbname": "d", "user": "u", "password": "p"}
	}
	if e := full(); requireExplicit(e, RoleApp) != nil || e["port"] != "5432" {
		t.Fatal("a full DSN passes and the port defaults to 5432")
	}
	for _, k := range []string{"host", "dbname", "user", "password"} {
		e := full()
		e[k] = ""
		if requireExplicit(e, RoleApp) == nil {
			t.Errorf("an empty %s must be refused", k)
		}
		delete(e, k)
		if requireExplicit(e, RoleApp) == nil {
			t.Errorf("a missing %s must be refused", k)
		}
	}
	for _, port := range []string{"0", "70000", "x", "1,2"} {
		e := full()
		e["port"] = port
		if requireExplicit(e, RoleApp) == nil {
			t.Errorf("port %q must be refused", port)
		}
	}
}

func TestKeyVariantsAreRefusedNotNormalised(t *testing.T) {
	const base = "postgres://app:dsn-pw@127.0.0.1:5432/draqen"
	if _, err := parseExplicit(base + "?sslmode=disable"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"?SSLMODE=disable", "?Sslmode=disable", "?sslmode%20=disable", "?SERVICE=x"} {
		if _, err := parseExplicit(base + q); err == nil {
			t.Errorf("%s must be refused", q)
		}
	}
}
