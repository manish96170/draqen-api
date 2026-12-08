package db

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// allowedDSNKeys are the only parameters a runtime DSN may carry. Everything else (service, passfile, sslcert, sslkey, sslpassword,
// channel_binding, sslcertmode, hostaddr, krb*, ...) is refused: a runtime role gets nothing from a file or the environment.
var allowedDSNKeys = []string{"host", "port", "dbname", "user", "password", "sslmode", "sslrootcert", "application_name", "connect_timeout", "target_session_attrs"}

var plainKey = regexp.MustCompile(`^[A-Za-z0-9_.%-]{1,40}$`)

// explicit is what a runtime DSN states itself, after percent-decoding and with keys canonicalised (database is dbname).
type explicit map[string]string

func (e explicit) addParam(k, v string) error {
	if k == "database" {
		k = "dbname"
	}
	if slices.Contains(sessionParams, k) {
		return fmt.Errorf("db: DSN sets session state %q; context and timeouts travel per transaction only", k)
	}
	if !slices.Contains(allowedDSNKeys, k) {
		if plainKey.MatchString(k) {
			return fmt.Errorf("db: DSN parameter %q is not allowed for a runtime role", k)
		}
		return errors.New("db: DSN carries a parameter that is not allowed for a runtime role")
	}
	if _, dup := e[k]; dup {
		return fmt.Errorf("db: DSN sets %q twice", k)
	}
	e[k] = v
	return nil
}

// parseExplicit reads a URL or keyword/value DSN into its explicit values. A key must match an allowed name exactly once decoded, so a
// percent-encoded or case variant of a refused key (%73ervice, SERVICE) is refused, never ignored.
func parseExplicit(dsn string) (explicit, error) {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		return parseURL(dsn)
	}
	return parseKeywords(dsn)
}

func parseURL(dsn string) (explicit, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return nil, errors.New("db: DSN is invalid (details withheld)")
	}
	e := explicit{}
	for _, kv := range [][2]string{{"host", u.Hostname()}, {"port", u.Port()}, {"dbname", strings.TrimPrefix(u.Path, "/")}} {
		if kv[1] == "" {
			continue
		}
		if err := e.addParam(kv[0], kv[1]); err != nil {
			return nil, err
		}
	}
	if u.User != nil {
		if name := u.User.Username(); name != "" {
			_ = e.addParam("user", name)
		}
		if pw, has := u.User.Password(); has {
			_ = e.addParam("password", pw)
		}
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, errors.New("db: DSN is invalid (details withheld)")
	}
	for k, vs := range q {
		if len(vs) != 1 {
			return nil, fmt.Errorf("db: DSN sets %q twice", k)
		}
		if err := e.addParam(k, vs[0]); err != nil {
			return nil, err
		}
	}
	return e, nil
}

func parseKeywords(s string) (explicit, error) {
	e, bad := explicit{}, errors.New("db: DSN is invalid (details withheld)")
	for s = strings.TrimLeft(s, " \t\n"); s != ""; s = strings.TrimLeft(s, " \t\n") {
		eq := strings.IndexByte(s, '=')
		if eq <= 0 {
			return nil, bad
		}
		key := strings.TrimSpace(s[:eq])
		val, rest, ok := keywordValue(strings.TrimLeft(s[eq+1:], " \t\n"))
		if !ok || strings.ContainsAny(key, " \t\n") {
			return nil, bad
		}
		if err := e.addParam(key, val); err != nil {
			return nil, err
		}
		s = rest
	}
	return e, nil
}

// keywordValue reads one value of a keyword/value DSN: 'quoted' with backslash escapes, or bare up to white space.
func keywordValue(s string) (val, rest string, ok bool) {
	var b strings.Builder
	quoted := strings.HasPrefix(s, "'")
	if quoted {
		s = s[1:]
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\' && i+1 < len(s):
			i++
			b.WriteByte(s[i])
		case quoted && c == '\'':
			return b.String(), s[i+1:], true
		case !quoted && (c == ' ' || c == '\t' || c == '\n'):
			return b.String(), s[i:], true
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), "", !quoted
}
