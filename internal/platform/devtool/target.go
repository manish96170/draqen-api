package devtool

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// devTarget is the database dq dev works on: its own compose Postgres, or the --dsn. A --dsn must be a postgres:// URL on a loopback host;
// another host needs --allow-remote and STAGE=dev set explicitly. The check is on the effective hosts (URL host, a host= parameter, a
// comma list, fallbacks) as the driver resolves them, not on the URL text. The environment's DB_*_DSN variables are never read.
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
	for k := range u.Query() {
		switch strings.ToLower(k) {
		case "service", "passfile", "hostaddr":
			return "", fmt.Errorf("--dsn parameter %q is not supported: it can send the connection somewhere this check cannot see", k)
		}
	}
	if e.DSNHosts == nil {
		return "", errors.New("--dsn cannot be verified in this binary (no DSN parser wired)")
	}
	hosts, err := e.DSNHosts(dsn)
	if err != nil || len(hosts) == 0 {
		return "", fmt.Errorf("--dsn cannot be parsed to its effective hosts: %v", err)
	}
	remote := ""
	for _, h := range hosts {
		if !isLoopback(h) {
			remote = h
			break
		}
	}
	if remote == "" {
		return dsn, nil
	}
	if !allowRemote {
		return "", fmt.Errorf("--dsn can connect to %q, which is not loopback; pass --allow-remote with STAGE=dev to use it", remote)
	}
	if e.Getenv("STAGE") != "dev" {
		return "", fmt.Errorf("--allow-remote needs STAGE=dev set explicitly (STAGE=%q)", e.Getenv("STAGE"))
	}
	return dsn, nil
}

// isLoopback: localhost, a loopback IP or a unix socket directory.
func isLoopback(h string) bool {
	if h == "localhost" || strings.HasPrefix(h, "/") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}
