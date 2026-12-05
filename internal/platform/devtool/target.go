package devtool

import (
	"fmt"
	"net"
	"net/url"
)

// devTarget is the database dq dev works on: its own compose Postgres, or the --dsn. A --dsn must be a postgres:// URL on a loopback host;
// another host needs --allow-remote and STAGE=dev set explicitly. The environment's DB_*_DSN variables are never read.
func (e Env) devTarget(dsn string, allowRemote bool) (string, error) {
	if dsn == "" {
		if allowRemote {
			return "", fmt.Errorf("%w: --allow-remote needs --dsn", ErrUsage)
		}
		return e.devDSN(), nil
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Hostname() == "" {
		return "", fmt.Errorf("%w: --dsn must be a postgres:// URL with a host", ErrUsage)
	}
	if isLoopback(u.Hostname()) {
		return dsn, nil
	}
	if !allowRemote {
		return "", fmt.Errorf("--dsn host %q is not loopback; pass --allow-remote with STAGE=dev to use it", u.Hostname())
	}
	if e.Getenv("STAGE") != "dev" {
		return "", fmt.Errorf("--allow-remote needs STAGE=dev set explicitly (STAGE=%q)", e.Getenv("STAGE"))
	}
	return dsn, nil
}

func isLoopback(h string) bool {
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}
