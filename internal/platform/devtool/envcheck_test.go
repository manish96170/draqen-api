package devtool

import (
	"net/url"
	"strings"
	"testing"
)

func TestDevDSNEscapesEnvironmentValues(t *testing.T) {
	env, _, _ := newEnv(t, &fakeRunner{}, "PG_USER", "u@192.0.2.1", "PG_PASSWORD", "pass@192.0.2.1:5432/db?host=192.0.2.1#x", "PG_DB", "db?host=192.0.2.1", "PG_PORT", "5432")
	u, err := url.Parse(env.devDSN())
	if err != nil || u.Hostname() != "127.0.0.1" || u.Port() != "5432" {
		t.Fatalf("%v %v", u, err)
	}
	if pw, _ := u.User.Password(); pw != "pass@192.0.2.1:5432/db?host=192.0.2.1#x" || u.User.Username() != "u@192.0.2.1" || u.Path != "/db?host=192.0.2.1" || u.Query().Get("host") != "" {
		t.Fatalf("a value left its part of the URL: %s", u)
	}
	got, err := env.devTarget("", false)
	if err != nil || !strings.Contains(got, "@127.0.0.1:5432/") {
		t.Fatalf("%q %v", got, err)
	}
}

func TestValidateEnv(t *testing.T) {
	bad := [][]string{{"PG_PORT", "5432@192.0.2.1"}, {"PG_PORT", "0"}, {"PG_PORT", "70000"}, {"PG_PORT", "05432"}, {"MINIO_PORT", "0.0.0.0:9000"},
		{"FLOCI_PORT", "4566/x"}, {"PORT", "x"}, {"PG_PASSWORD", "a\nb"}, {"PG_USER", "a\x00b"}, {"PG_DB", "a\x7f"}, {"HTTP_ADDR", "0.0.0.0:8080"},
		{"HTTP_ADDR", "evil.example.com:80"}, {"HTTP_ADDR", "127.0.0.1"}, {"HTTP_ADDR", "127.0.0.1:80/x#"}, {"HTTP_ADDR", "192.0.2.1:80"}}
	for _, kv := range bad {
		env, _, _ := newEnv(t, &fakeRunner{}, kv...)
		if env.validateEnv() == nil {
			t.Errorf("%v accepted", kv)
		}
		r := &fakeRunner{}
		env, _, _ = newEnv(t, r, kv...)
		env.Migrate = migrateRecorder(new([]string))
		if c := run(env, "dev", "--stub", "--no-seed"); c != ExitFail || len(r.lines()) != 0 {
			t.Errorf("dev with %v: exit %d, ran %v", kv, c, r.lines())
		}
		if c := run(env, "up"); c != ExitFail || len(r.lines()) != 0 {
			t.Errorf("up with %v: exit %d, ran %v", kv, c, r.lines())
		}
	}
	for _, kv := range [][]string{{"PG_PORT", "55432"}, {"HTTP_ADDR", ":8081"}, {"HTTP_ADDR", "localhost:8081"}, {"HTTP_ADDR", "[::1]:8081"}, {"PG_PASSWORD", "p@ss/w:rd?"}} {
		env, _, _ := newEnv(t, &fakeRunner{}, kv...)
		if err := env.validateEnv(); err != nil {
			t.Errorf("%v: %v", kv, err)
		}
	}
	env, _, _ := newEnv(t, &fakeRunner{}, "HTTP_ADDR", "localhost:8081")
	if a := env.serverAddr(); a != "127.0.0.1:8081" {
		t.Fatal(a)
	}
	env, _, _ = newEnv(t, &fakeRunner{}, "HTTP_ADDR", ":8082")
	if a := env.serverAddr(); a != "127.0.0.1:8082" {
		t.Fatal(a)
	}
}
