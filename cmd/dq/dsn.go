//go:build ops

package main

import "github.com/jackc/pgx/v5/pgconn"

// dsnHosts is every host the driver would try for dsn: the primary and each fallback, after pgx has applied host= parameters, comma lists
// and the PG* environment. It parses only; nothing is dialled.
func dsnHosts(dsn string) ([]string, error) {
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	hosts := []string{cfg.Host}
	for _, f := range cfg.Fallbacks {
		hosts = append(hosts, f.Host)
	}
	return hosts, nil
}
