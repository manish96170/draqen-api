package devtool

import (
	"bytes"
	"context"
	"net/url"
	"strings"
	"sync"
	"testing"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// fakeRunner records every command as "name arg arg" and fails the ones for which fail returns an error.
type fakeRunner struct {
	mu   sync.Mutex
	cmds []Cmd
	fail func(Cmd) error
	run  func(context.Context, Cmd) error // replaces the default, for the server process
}

func (f *fakeRunner) Run(ctx context.Context, c Cmd) error {
	f.mu.Lock()
	f.cmds = append(f.cmds, c)
	f.mu.Unlock()
	if f.run != nil && c.Name != "docker" {
		return f.run(ctx, c)
	}
	if f.fail != nil {
		return f.fail(c)
	}
	return nil
}

func (f *fakeRunner) lines() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.cmds))
	for i, c := range f.cmds {
		out[i] = c.Name + " " + strings.Join(c.Args, " ")
	}
	return out
}

func newEnv(t *testing.T, r *fakeRunner, kv ...string) (Env, *syncBuf, *syncBuf) {
	t.Helper()
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	out, errb := &syncBuf{}, &syncBuf{}
	return Env{Root: t.TempDir(), Stdout: out, Stderr: errb, Getenv: func(k string) string { return m[k] }, Run: r.Run,
		LookPath: func(string) (string, error) { return "", errNotFound{} }, DSNHosts: fakeHosts}, out, errb
}

type errNotFound struct{}

func (errNotFound) Error() string { return "not found" }

func hasLine(lines []string, sub string) bool {
	for _, l := range lines {
		if strings.Contains(l, sub) {
			return true
		}
	}
	return false
}

// fakeHosts mimics the driver for the cases the tests use: a host= parameter replaces the URL host, and a comma list is several hosts.
func fakeHosts(dsn string) ([]string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return nil, err
	}
	h := u.Hostname()
	if q := u.Query().Get("host"); q != "" {
		h = q
	}
	return strings.Split(h, ","), nil
}
