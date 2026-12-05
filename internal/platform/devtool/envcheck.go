package devtool

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

func hasControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

func validPort(p string) bool {
	n, err := strconv.Atoi(p)
	return err == nil && n >= 1 && n <= 65535 && strconv.Itoa(n) == p
}

// normAddr checks a listen address and returns it with a literal loopback host: ":8080" and "localhost:8080" become 127.0.0.1:8080. Any
// other host (0.0.0.0, a name, another IP) is refused: dq dev binds and polls loopback only.
func normAddr(a string) (string, error) {
	h, p, err := net.SplitHostPort(a)
	if err != nil || !validPort(p) {
		return "", fmt.Errorf("listen address %q is not host:port with a numeric port", a)
	}
	if h == "" || isLocalhostName(h) {
		h = "127.0.0.1"
	}
	if ip := net.ParseIP(h); ip == nil || !ip.IsLoopback() {
		return "", fmt.Errorf("listen address host %q is not a loopback IP", h)
	}
	return net.JoinHostPort(h, p), nil
}

// validateEnv refuses environment values that dq dev and dq up put into a DSN, a URL, a listen address or the compose port mapping:
// every *_PORT must be a number, the Postgres user, password and database must have no control characters, and HTTP_ADDR must be loopback.
func (e Env) validateEnv() error {
	for _, k := range []string{"PG_PORT", "MINIO_PORT", "MINIO_CONSOLE_PORT", "SMTP_PORT", "MAILPIT_UI_PORT", "FLOCI_PORT", "PORT"} {
		if v := e.Getenv(k); v != "" && !validPort(v) {
			return fmt.Errorf("%s must be a port number (1-65535)", k)
		}
	}
	for _, k := range []string{"PG_USER", "PG_PASSWORD", "PG_DB"} {
		if hasControl(e.Getenv(k)) {
			return fmt.Errorf("%s contains a control character", k)
		}
	}
	if a := e.Getenv("HTTP_ADDR"); a != "" {
		if _, err := normAddr(a); err != nil {
			return err
		}
	}
	return nil
}
