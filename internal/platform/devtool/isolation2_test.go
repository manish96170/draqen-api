package devtool

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestServerChildDropsEveryDatabaseSecretVariable(t *testing.T) {
	for k, want := range map[string]bool{"DB_MIGRATE_DSN_FILE": true, "DB_APP_FILE": true, "DB_SYSTEM_DSN": true, "DB_APP_DSN_SECRET_ARN": true,
		"DB_POOL_MAX": false, "STAGE": false, "HTTP_ADDR": false} {
		if isDBSecretVar(k) != want {
			t.Errorf("%s: want %v", k, want)
		}
	}
	var srv Cmd
	r := &fakeRunner{run: func(_ context.Context, c Cmd) error { srv = c; return errors.New("x") }}
	env, _, _ := newEnv(t, r, "HTTP_ADDR", freeAddr(t))
	env.Migrate = migrateRecorder(new([]string))
	run(env, "dev", "--no-seed", "--timeout", "1s")
	if !srv.NoDB {
		t.Fatal("the server child keeps inherited DB_*_FILE variables")
	}
}

// localhost is a name the driver would resolve after the check; devTarget hands back a DSN with the literal address instead, so the
// answer of a hosts file or resolver can never matter. Names that merely start with localhost stay names and are refused.
func TestLocalhostIsRewrittenToALiteralAddress(t *testing.T) {
	env, _, _ := newEnv(t, &fakeRunner{}, "STAGE", "dev")
	for in, want := range map[string]string{
		"postgres://u:p%40x@localhost:5/d?sslmode=disable": "postgres://u:p%40x@127.0.0.1:5/d?sslmode=disable",
		"postgres://u:p@LOCALHOST/d":                       "postgres://u:p@127.0.0.1/d",
		"postgres://u:p@localhost./d":                      "postgres://u:p@127.0.0.1/d",
		"postgres://u:p@127.0.0.1:5/d?host=localhost":      "postgres://u:p@127.0.0.1:5/d?host=127.0.0.1",
		"postgres://u:p@127.0.0.1:5/d?host=localhost,::1":  "postgres://u:p@127.0.0.1:5/d?host=127.0.0.1%2C%3A%3A1",
		"postgres://u:p@[::1]:5/d":                         "postgres://u:p@[::1]:5/d",
		"postgres://u:p@127.0.0.1:5/d?host=/var/run/pg":    "postgres://u:p@127.0.0.1:5/d?host=%2Fvar%2Frun%2Fpg",
	} {
		got, err := env.devTarget(in, false)
		if err != nil || got != want {
			t.Errorf("%s: got %q err %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"postgres://u:p@localhost.evil.test/d", "postgres://u:p@notlocalhost/d", "postgres://u:p@127.0.0.1/d?host=localhost.x"} {
		if got, err := env.devTarget(in, false); err == nil {
			t.Errorf("%s accepted as %q", in, got)
		}
	}
	if d := env.devDSN(); strings.Contains(d, "localhost") {
		t.Fatal(d)
	}
}
