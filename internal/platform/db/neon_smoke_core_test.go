package db

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var stateRE = regexp.MustCompile(`^[0-9A-Z]{5}$`)

// safeState is the only error detail the smoke may print: a well-formed five-character SQLSTATE, else a fixed word. A server (or a
// man in the middle) controls the code field, so it is validated rather than trusted.
func safeState(err error) string {
	s := sqlState(err)
	switch {
	case s == "":
		return "none"
	case stateRE.MatchString(s):
		return s
	}
	return "invalid"
}

var urlRE = regexp.MustCompile(`(?i)postgres(ql)?://\S+`)

// reporter is the single output path of the smoke. Everything printed passes scrub, which removes every known secret (both URLs, the
// passwords, user names and host names) and any URL-looking text; errors are never wrapped or formatted, only step names and SQLSTATEs.
type reporter struct {
	out     func(string)
	secrets []string
}

func newReporter(out func(string), urls ...string) *reporter {
	r := &reporter{out: out}
	for _, raw := range urls {
		r.secrets = append(r.secrets, raw)
		if u, err := url.Parse(raw); err == nil {
			pw, _ := u.User.Password()
			r.secrets = append(r.secrets, pw, u.User.Username(), u.Hostname(), u.Host)
		}
	}
	return r
}

func (r *reporter) addSecret(s string) { r.secrets = append(r.secrets, s) }

func (r *reporter) scrub(s string) string {
	s = urlRE.ReplaceAllString(s, "[redacted-url]")
	for _, sec := range r.secrets {
		if len(sec) >= 3 {
			s = strings.ReplaceAll(s, sec, "[redacted]")
		}
	}
	return s
}

func (r *reporter) logf(format string, a ...any) { r.out(r.scrub(fmt.Sprintf(format, a...))) }

type smokeSession interface {
	Exec(ctx context.Context, sql string) error
	TenantCount(ctx context.Context, schema, ws string) (int, error)
	NoBypass(ctx context.Context) (bool, error)
	Close()
}

// smokeDial connects (with the wake retry) and reports the attempts used.
type smokeDial func(ctx context.Context, dsn string) (smokeSession, int, error)

type smokeCfg struct {
	Pooled, Direct string
	Suffix, Pass   string
	AsRole         func(raw, role, pw string) string
}

func stepErr(step string, err error) error {
	return fmt.Errorf("step %s: sqlstate %s", step, safeState(err))
}

// runSmoke creates a throwaway role, schema and RLS table on the spikes branch, reads through the pooler as that role and drops it all.
// The returned error carries only the step name and a validated SQLSTATE.
func runSmoke(ctx context.Context, rep *reporter, dial smokeDial, c smokeCfg) (err error) {
	rep.addSecret(c.Pass)
	owner, _, derr := dial(ctx, c.Direct)
	if derr != nil {
		return stepErr("connect-direct", derr)
	}
	defer owner.Close()
	role := "draqen_smoke_" + c.Suffix
	defer func() {
		bg, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		for _, q := range []string{"DROP SCHEMA IF EXISTS " + role + " CASCADE", "DROP OWNED BY " + role, "DROP ROLE IF EXISTS " + role} {
			if e := owner.Exec(bg, q); e != nil {
				rep.logf("cleanup step failed (sqlstate %s): drop schema and role %s by hand on the spikes branch", safeState(e), role)
			}
		}
	}()
	for _, s := range seedSteps(role, c.Pass) {
		if e := owner.Exec(ctx, s.sql); e != nil {
			return stepErr(s.name, e)
		}
	}
	app, attempts, aerr := dial(ctx, c.AsRole(c.Pooled, role, c.Pass))
	if aerr != nil {
		return stepErr("connect-pooled", aerr)
	}
	defer app.Close()
	rep.logf("connected through the pooler after %d attempt(s)", attempts)
	for _, w := range []struct {
		ws   string
		want int
	}{{"00000000-0000-0000-0000-00000000000a", 1}, {"", 0}} {
		n, e := app.TenantCount(ctx, role, w.ws)
		if e != nil {
			return stepErr("tenant-read", e)
		}
		if n != w.want {
			return errors.New("step tenant-read: unexpected row count (RLS not isolating)")
		}
	}
	if ok, e := app.NoBypass(ctx); e != nil || !ok {
		return stepErr("role-check", e)
	}
	return nil
}

type seedStep struct{ name, sql string }

func seedSteps(role, pw string) []seedStep {
	t := role + ".items"
	return []seedStep{
		{"create-role", "CREATE ROLE " + role + " LOGIN PASSWORD '" + pw + "' NOSUPERUSER NOBYPASSRLS NOINHERIT"},
		{"create-schema", "CREATE SCHEMA " + role},
		{"create-table", "CREATE TABLE " + t + " (workspace_id uuid NOT NULL, v int NOT NULL)"},
		{"rls", "ALTER TABLE " + t + " ENABLE ROW LEVEL SECURITY; ALTER TABLE " + t + " FORCE ROW LEVEL SECURITY"},
		{"policy", "CREATE POLICY tenant ON " + t + " USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid)"},
		{"seed", "INSERT INTO " + t + " VALUES ('00000000-0000-0000-0000-00000000000a', 1), ('00000000-0000-0000-0000-00000000000b', 2)"},
		{"grant", "GRANT USAGE ON SCHEMA " + role + " TO " + role + "; GRANT SELECT ON " + t + " TO " + role},
	}
}
