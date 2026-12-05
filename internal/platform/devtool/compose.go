package devtool

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const devCompose = "deploy/compose/dev.yml"

// slug is DQ_COMPOSE_PROJECT (or the checkout directory name) reduced to what Compose accepts in a project name.
func (e Env) slug() string {
	s := e.Getenv("DQ_COMPOSE_PROJECT")
	if s == "" {
		abs, _ := filepath.Abs(e.Root)
		s = filepath.Base(abs)
	}
	s = strings.Trim(regexp.MustCompile(`[^a-z0-9_-]+`).ReplaceAllString(strings.ToLower(s), "-"), "-_")
	if s == "" {
		s = "x"
	}
	return s
}

// suffix is 8 hex digits of the absolute checkout path, so two checkouts never share a project even with the same slug.
func (e Env) suffix() string {
	abs, _ := filepath.Abs(e.Root)
	h := sha256.Sum256([]byte(abs))
	return hex.EncodeToString(h[:4])
}

// project is the Compose project of `dq dev`: dq-dev-<slug>-<hash8>. flociProject is that of `dq up`: dq-floci-<slug>-<hash8>. The
// prefixes differ, so the two names can never be equal, whatever the slugs are (slug "alpha-floci" and "alpha" included).
func (e Env) project() string      { return "dq-dev-" + e.slug() + "-" + e.suffix() }
func (e Env) flociProject() string { return "dq-floci-" + e.slug() + "-" + e.suffix() }

func (e Env) compose(ctx context.Context, project string, profiles []string, args ...string) error {
	a := []string{"compose", "-p", project, "-f", devCompose}
	for _, p := range profiles {
		a = append(a, "--profile", p)
	}
	return e.do(ctx, nil, "docker", append(a, args...)...)
}

func (e Env) pick(key, def string) string {
	if v := e.Getenv(key); v != "" {
		return v
	}
	return def
}

// devDSN is the owner DSN of the dev Postgres of deploy/compose/dev.yml: a literal 127.0.0.1, a throwaway database. It is built with
// net/url, so a password, user or database name that contains @, /, ? or : stays inside its own part of the URL; devTarget still checks the
// effective hosts of the result like it does for --dsn.
func (e Env) devDSN() string {
	u := url.URL{Scheme: "postgres", User: url.UserPassword(e.pick("PG_USER", "draqen_owner"), e.pick("PG_PASSWORD", "draqen_dev")),
		Host: net.JoinHostPort("127.0.0.1", e.pick("PG_PORT", "5432")), RawQuery: "sslmode=disable"}
	u.Path = "/" + e.pick("PG_DB", "draqen")
	return u.String()
}

// dsnKeys are the database variables dq dev never inherits: it uses its own compose Postgres (or --dsn) and nothing from the environment.
func dsnKeys() []string {
	var out []string
	for _, k := range []string{"DB_APP_DSN", "DB_SYSTEM_DSN", "DB_AUTH_DSN", "DB_MIGRATE_DSN"} {
		out = append(out, k, k+"_SSM", k+"_SECRET_ARN")
	}
	return out
}

// withDev answers the dev settings for the variables the processes need: the two DSNs are always dsn, every other database variable is
// empty, and the rest comes from the real environment, then the dev defaults.
func (e Env) withDev(dsn string) func(string) string {
	def := map[string]string{"QUEUE_MODE": "postgres", "STAGE": "dev", "MIGRATE_ON_BOOT": "false", "APP_RELEASE": "0.0.0"}
	return func(k string) string {
		switch k {
		case "DB_APP_DSN", "DB_MIGRATE_DSN":
			return dsn
		}
		if slices.Contains(dsnKeys(), k) {
			return ""
		}
		if v := e.Getenv(k); v != "" {
			return v
		}
		return def[k]
	}
}

func envPairs(get func(string) string, keys ...string) []string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+get(k))
	}
	return out
}

// serverAddr is the listen address of the dev server: HTTP_ADDR (or :PORT), a literal host. An empty host or localhost becomes 127.0.0.1.
// validateEnv has already refused anything normAddr rejects, so the empty result is not used.
func (e Env) serverAddr() string {
	a, _ := normAddr(e.pick("HTTP_ADDR", ":"+e.pick("PORT", "8080")))
	return a
}

func healthURL(addr string) string {
	if strings.HasPrefix(addr, ":") {
		addr = "localhost" + addr
	}
	return "http://" + addr + "/v1/health"
}
