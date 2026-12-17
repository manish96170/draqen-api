package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ports/secretstore"
)

const (
	refCur  = "ssm://dq/test/cursor-cur"
	refPrev = "ssm://dq/test/cursor-prev"
)

func cursorEnv(extra ...string) Lookup {
	return env(append([]string{"DB_APP_DSN", dsn, "QUEUE_MODE", "postgres", "CURSOR_KEY_REF", refCur}, extra...)...)
}

func cursorStore(t *testing.T, vals map[string][]byte) *secretstore.Fake {
	t.Helper()
	f, err := secretstore.NewFake()
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range vals {
		if err := f.Set(k, v); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func rootBytes(tag string) []byte { return bytes.Repeat([]byte(tag), 32) }

func TestBuildHoldsTheCursorKeyFromTheSecretStore(t *testing.T) {
	o := fullOptions(cursorEnv())
	o.CursorKeys = cursorStore(t, map[string][]byte{refCur: rootBytes("a")})
	a, err := BuildWith(context.Background(), o, db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(context.Background()) })
	k1, err := a.DeriveKey("cycles")
	k2, _ := a.DeriveKey("versions")
	if err != nil || len(k1) != 32 || bytes.Equal(k1, k2) {
		t.Fatalf("DeriveKey: %v", err)
	}
}

func TestBuildReadsTheCursorKeyFromSSMByDefault(t *testing.T) {
	f := &fakeSSM{vals: map[string]string{"dq/test/cursor-cur": string(rootBytes("a"))}}
	o := fullOptions(cursorEnv())
	o.SSM = f
	a, err := BuildWith(context.Background(), o, db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	_ = a.Close(context.Background())
	if a.Cursors == nil {
		t.Fatal("no cursor ring")
	}
}

func TestBuildFailsWhenTheCursorSecretIsMissing(t *testing.T) {
	root := string(rootBytes("a"))
	cases := map[string]*secretstore.Fake{
		"missing": cursorStore(t, nil),
		"short":   cursorStore(t, map[string][]byte{refCur: []byte("short-" + "secret")}),
	}
	for name, st := range cases {
		o := fullOptions(cursorEnv())
		o.CursorKeys = st
		_, err := BuildWith(context.Background(), o, db.ProfileAPI)
		if err == nil {
			t.Fatalf("%s: start-up must fail", name)
		}
		if msg := err.Error(); strings.Contains(msg, "short-") || strings.Contains(msg, root) || strings.Contains(msg, "cursor-cur") {
			t.Errorf("%s: error leaks: %v", name, err)
		}
	}
	o := fullOptions(cursorEnv("CURSOR_KEY_PREVIOUS_REFS", refPrev))
	o.CursorKeys = cursorStore(t, map[string][]byte{refCur: rootBytes("a")})
	if _, err := BuildWith(context.Background(), o, db.ProfileAPI); err == nil || !strings.Contains(err.Error(), "CURSOR_KEY_PREVIOUS_REFS") {
		t.Errorf("a missing previous key must fail start-up: %v", err)
	}
}

func TestBuildRequireCursorKeyFailsWithoutAReference(t *testing.T) {
	o := fullOptions(env("DB_APP_DSN", dsn, "QUEUE_MODE", "postgres"))
	o.RequireCursorKey = true
	_, err := BuildWith(context.Background(), o, db.ProfileAPI)
	var ce *ConfigError
	if !errors.As(err, &ce) || len(ce.Missing) != 1 || ce.Missing[0] != "CURSOR_KEY_REF" {
		t.Fatalf("err = %v", err)
	}
	o.RequireCursorKey = false
	a, err := BuildWith(context.Background(), o, db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(context.Background()) })
	if _, err := a.DeriveKey("cycles"); err == nil {
		t.Fatal("DeriveKey without a server key must fail")
	}
}

func TestBuildRotationKeepsOldCursorsValid(t *testing.T) {
	build := func(st secretstore.Store, extra ...string) *App {
		o := fullOptions(cursorEnv(extra...))
		o.CursorKeys = st
		a, err := BuildWith(context.Background(), o, db.ProfileAPI)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = a.Close(context.Background()) })
		return a
	}
	before := build(cursorStore(t, map[string][]byte{refCur: rootBytes("a")}))
	tok, _ := before.Cursors.Seal("cycles", []byte("b"), []byte("p"))
	after := build(cursorStore(t, map[string][]byte{refCur: rootBytes("b"), refPrev: rootBytes("a")}), "CURSOR_KEY_PREVIOUS_REFS", refPrev)
	if got, err := after.Cursors.Open("cycles", []byte("b"), tok); err != nil || string(got) != "p" {
		t.Fatalf("a cursor signed before the rotation must verify: %v", err)
	}
}

func TestCursorRefsAreValidatedAndNeverEchoed(t *testing.T) {
	for _, l := range []Lookup{
		cursorEnv("CURSOR_KEY_REF", "not-a-reference"),
		env("DB_APP_DSN", dsn, "CURSOR_KEY_PREVIOUS_REFS", refPrev),
	} {
		_, err := LoadFrom(l, db.ProfileAPI)
		if err == nil || strings.Contains(err.Error(), "not-a-reference") || strings.Contains(err.Error(), refPrev) {
			t.Errorf("err = %v", err)
		}
	}
}

func TestNoKeyInFormattedAppOrSettings(t *testing.T) {
	o := fullOptions(cursorEnv())
	o.CursorKeys = cursorStore(t, map[string][]byte{refCur: rootBytes("q")})
	a, err := BuildWith(context.Background(), o, db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(context.Background()) })
	d, _ := a.DeriveKey("cycles")
	out := fmt.Sprintf("%v %+v %#v", a.Cursors, a.Cursors, a.Cursors)
	if strings.Contains(out, string(rootBytes("q"))) || strings.Contains(out, fmt.Sprintf("%x", d)) {
		t.Fatal("a key reached a formatted value")
	}
}

type cursorMod struct{ got *[]byte }

func (cursorMod) Name() string { return "cycles" }
func (m cursorMod) Register(app *App) error {
	k, err := app.DeriveKey("cycles")
	*m.got = k
	return err
}

func TestModuleObtainsItsDerivedKeyDuringRegister(t *testing.T) {
	var got []byte
	o := fullOptions(cursorEnv())
	o.CursorKeys = cursorStore(t, map[string][]byte{refCur: rootBytes("a")})
	a, err := BuildWith(context.Background(), o, db.ProfileAPI, cursorMod{got: &got})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(context.Background()) })
	want, _ := a.DeriveKey("cycles")
	if len(got) != 32 || !bytes.Equal(got, want) {
		t.Fatal("the module did not receive the derived key in Register")
	}
}
