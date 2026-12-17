package bootstrap

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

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
