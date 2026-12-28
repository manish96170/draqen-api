package health

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/transports"
)

type prober struct {
	st    db.Status
	calls int
}

func (p *prober) Probe(context.Context) db.Status { p.calls++; return p.st }

func TestLiveDoesNoIO(t *testing.T) {
	resp, err := Live("r1")(context.Background(), nil)
	if err != nil || resp.Status != http.StatusOK || resp.Body.(map[string]string)["status"] != "ok" {
		t.Fatalf("%v %+v", err, resp)
	}
}

func TestReadyOKReportsMode(t *testing.T) {
	resp, err := Ready(&prober{st: db.Status{Mode: db.ModeNeon, Reachable: true}})(context.Background(), nil)
	if err != nil || resp.Body.(map[string]string)["db_mode"] != "neon" {
		t.Fatalf("%v %+v", err, resp)
	}
}

func TestReadyIs503WhenDBDownOrMissing(t *testing.T) {
	for name, p := range map[string]db.Prober{"down": &prober{}, "nil": nil} {
		_, err := Ready(p)(context.Background(), nil)
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Status != http.StatusServiceUnavailable || ae.Code != apperr.CodeServiceUnavailable {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSchemaVersionIsHighestAcrossModules(t *testing.T) {
	st := db.Status{MigrationHead: map[string]string{"a": "20261201000000", "b": "20261228000000", "c": "x"}}
	if got := SchemaVersion(st); got != 20261228000000 {
		t.Errorf("got %d", got)
	}
	if SchemaVersion(db.Status{}) != 0 {
		t.Error("empty head must be 0")
	}
}

func versionJSON(t *testing.T, h func() (any, http.Header)) map[string]any {
	t.Helper()
	b, _ := h()
	raw, _ := json.Marshal(b)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return m
}

func TestVersionKeepsF00FieldsAndAddsF27Fields(t *testing.T) {
	p := &prober{st: db.Status{Reachable: true, MigrationHead: map[string]string{"m": "42"}}}
	in := Info{Release: "1.0", GitSHA: "abc", APIVersion: "v1", Stage: "dev", MinUIVersion: "0.9", BuiltAt: "2026-12-28T00:00:00Z",
		Transports: transports.Advertise(transports.Config{}, transports.URLs{})}
	now := time.Unix(0, 0)
	h := Version(in, p, func() time.Time { return now })
	call := func() map[string]any {
		return versionJSON(t, func() (any, http.Header) {
			r, err := h(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if r.Headers.Get("Cache-Control") != "public, max-age=30" {
				t.Errorf("cache header %q", r.Headers.Get("Cache-Control"))
			}
			return r.Body, r.Headers
		})
	}
	m := call()
	for k, want := range map[string]any{"version": "1.0", "git_sha": "abc", "commit": "abc", "api_version": "v1", "stage": "dev", "schema_version": float64(42)} {
		if m[k] != want {
			t.Errorf("%s = %v, want %v", k, m[k], want)
		}
	}
	tr, _ := m["transports"].(map[string]any)
	if tr["push"] != "none" || tr["collab"] != "none" || tr["push_url"] != nil {
		t.Errorf("transports %v (RULE-26)", tr)
	}
	call()
	if p.calls != 1 {
		t.Errorf("schema version probed %d times within the ttl", p.calls)
	}
	now = now.Add(time.Minute)
	call()
	if p.calls != 2 {
		t.Errorf("ttl expiry did not re-probe: %d", p.calls)
	}
}

func TestVersionOmitsSchemaVersionWhenDBDown(t *testing.T) {
	h := Version(Info{Release: "1"}, &prober{}, nil)
	r, _ := h(context.Background(), nil)
	raw, _ := json.Marshal(r.Body)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	if _, ok := m["schema_version"]; ok {
		t.Errorf("schema_version present: %v", m)
	}
}

func TestRegistryRunsSortedAndTimesOut(t *testing.T) {
	reg := NewRegistry(nil)
	reg.Add("b", func(context.Context) error { return nil })
	reg.Add("a", func(context.Context) error { return errors.New("x") })
	reg.Add("slow", func(ctx context.Context) error { <-ctx.Done(); return nil })
	got := reg.Run(context.Background(), 20*time.Millisecond)
	if len(got) != 3 || got[0].Component != "a" || got[0].OK || !got[1].OK || got[2].OK {
		t.Errorf("%+v", got)
	}
	if reg.RunOne(context.Background(), "nope", time.Second).OK {
		t.Error("unknown check must not be OK")
	}
}

func TestRegistryDuplicatePanics(t *testing.T) {
	reg := NewRegistry(nil)
	reg.Add("a", func(context.Context) error { return nil })
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	reg.Add("a", func(context.Context) error { return nil })
}

func TestDBCheck(t *testing.T) {
	if DBCheck(&prober{st: db.Status{Reachable: true}})(context.Background()) != nil || DBCheck(&prober{})(context.Background()) == nil {
		t.Error("db check")
	}
}
