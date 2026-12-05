package devtool

import (
	"context"
	"fmt"
	"strings"
)

const (
	devCompose = "deploy/compose/dev.yml"
	devProject = "draqen-dev"
)

// project is the Compose project name; DQ_COMPOSE_PROJECT lets two checkouts (or a test) run side by side without sharing containers.
func (e Env) project() string {
	if p := e.Getenv("DQ_COMPOSE_PROJECT"); p != "" {
		return p
	}
	return devProject
}

// flociProject is the separate Compose project of `dq up`: it never shares containers or volumes with `dq dev`.
func (e Env) flociProject() string { return e.project() + "-floci" }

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

// devDSN is the owner DSN of the dev Postgres from deploy/compose/dev.yml. It is a local throwaway database; a different DB_APP_DSN in the
// environment wins.
func (e Env) devDSN() string {
	return fmt.Sprintf("postgres://%s:%s@localhost:%s/%s?sslmode=disable", e.pick("PG_USER", "draqen_owner"),
		e.pick("PG_PASSWORD", "draqen_dev"), e.pick("PG_PORT", "5432"), e.pick("PG_DB", "draqen"))
}

// withDev returns a lookup that answers the dev defaults for the variables the processes need and the real environment for the rest.
func (e Env) withDev() func(string) string {
	dsn := e.devDSN()
	def := map[string]string{"DB_APP_DSN": dsn, "DB_MIGRATE_DSN": dsn, "QUEUE_MODE": "postgres", "STAGE": "dev", "MIGRATE_ON_BOOT": "false", "APP_RELEASE": "0.0.0"}
	return func(k string) string {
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

func (e Env) serverAddr() string {
	if a := e.Getenv("HTTP_ADDR"); a != "" {
		return a
	}
	return "127.0.0.1:" + e.pick("PORT", "8080")
}

func healthURL(addr string) string {
	if strings.HasPrefix(addr, ":") {
		addr = "localhost" + addr
	}
	return "http://" + addr + "/v1/health"
}
