package migrate

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestEnvReferencesAreRestrictedToDraqenNames(t *testing.T) {
	env := map[string]string{"DRAQEN_OK": "v", "DQ_OK": "v", "PGPASSWORD": "v", "DB_MIGRATE_DSN": "v", "DB_MIGRATE_DSN_X": "v", "AWS_SECRET_ACCESS_KEY": "v", "HOME": "v", "DRAQEN_": "v", "DQ_lower": "v"}
	r := DefaultResolver(func(k string) string { return env[k] })
	for name, want := range map[string]bool{"DRAQEN_OK": true, "DQ_OK": true, "PGPASSWORD": false, "DB_MIGRATE_DSN": false, "DB_MIGRATE_DSN_X": false,
		"AWS_SECRET_ACCESS_KEY": false, "HOME": false, "DRAQEN_": false, "DQ_lower": false} {
		if _, err := r(context.Background(), "env:"+name); (err == nil) != want {
			t.Errorf("env:%s resolved=%v want %v", name, err == nil, want)
		}
		if refAllowed("env:"+name) != want {
			t.Errorf("refAllowed env:%s want %v", name, want)
		}
	}
	p := okParams()
	p.Refs["draqen_app"] = "env:PGPASSWORD"
	if err := Roles(context.Background(), p); err == nil || strings.Contains(err.Error(), "PGPASSWORD") {
		t.Errorf("validate must refuse a denied name without echoing it: %v", err)
	}
	if _, err := ParseRefs("draqen_app=env:AWS_SESSION_TOKEN"); err == nil {
		t.Error("ParseRefs accepts an AWS_ variable")
	}
}

func TestFileReferencesRefuseSymlinksModesAndSize(t *testing.T) {
	d := t.TempDir()
	write := func(name string, content string, mode os.FileMode) string {
		p := filepath.Join(d, name)
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	good := write("good", "a-long-enough-secret-value\n", 0o600)
	ro := write("ro", "a-long-enough-secret-value", 0o400)
	r := DefaultResolver(func(string) string { return "" })
	ctx := context.Background()
	if v, err := r(ctx, "file:"+good); err != nil || v != "a-long-enough-secret-value" {
		t.Fatalf("%q %v", v, err)
	}
	if _, err := r(ctx, "file:"+ro); err != nil {
		t.Fatalf("0400: %v", err)
	}
	link := filepath.Join(d, "link")
	if err := os.Symlink(good, link); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]string{"symlink": link, "mode 0644": write("m644", "a-long-enough-secret-value", 0o644), "mode 0640": write("m640", "a-long-enough-secret-value", 0o640),
		"mode 0700": write("m700", "a-long-enough-secret-value", 0o700), "too big": write("big", strings.Repeat("x", maxSecretFile+1), 0o600), "empty": write("empty", "", 0o600),
		"directory": d, "missing": filepath.Join(d, "nope")} {
		if v, err := r(ctx, "file:"+p); err == nil || v != "" {
			t.Errorf("%s resolved", name)
		}
	}
}

// The verifier carries the standard cost and salt and parses back: the stored key is recomputable from the password and the embedded salt.
func TestVerifierCarriesIterationsAndSaltAndParsesBack(t *testing.T) {
	pw := "correct-horse-battery-staple"
	v, err := scramVerifier(pw)
	if err != nil {
		t.Fatal(err)
	}
	rest, ok := strings.CutPrefix(v, "SCRAM-SHA-256$")
	if !ok {
		t.Fatal(v)
	}
	iterSalt, keys, _ := strings.Cut(rest, "$")
	iter, saltB64, _ := strings.Cut(iterSalt, ":")
	n, err := strconv.Atoi(iter)
	if err != nil || n < 4096 {
		t.Fatalf("iterations %q", iter)
	}
	salt, err := base64.StdEncoding.DecodeString(saltB64)
	if err != nil || len(salt) != 16 {
		t.Fatalf("salt %d bytes: %v", len(salt), err)
	}
	stored, server, _ := strings.Cut(keys, ":")
	sk, e1 := base64.StdEncoding.DecodeString(stored)
	srv, e2 := base64.StdEncoding.DecodeString(server)
	if e1 != nil || e2 != nil || len(sk) != sha256.Size || len(srv) != sha256.Size {
		t.Fatal("keys do not decode to 32 bytes")
	}
	if want := scramStoredKey(t, pw, salt, n); want != stored {
		t.Fatal("the stored key does not match the password, salt and iterations")
	}
}

func TestPrincipalProblem(t *testing.T) {
	for _, c := range []struct {
		cur, sess    string
		super, mkrol bool
		bad          bool
	}{{"boot", "boot", false, true, false}, {"draqen_owner", "draqen_owner", false, true, false}, {"postgres", "postgres", true, false, false},
		{"boot", "other", false, true, true}, {"boot", "boot", false, false, true}, {"draqen_app", "draqen_app", false, true, true}, {"draqen_definer", "draqen_definer", true, true, true}} {
		if (principalProblem(c.cur, c.sess, c.super, c.mkrol) != "") != c.bad {
			t.Errorf("%+v", c)
		}
	}
}

func scramStoredKey(t *testing.T, pw string, salt []byte, n int) string {
	t.Helper()
	salted, err := pbkdf2.Key(sha256.New, pw, salt, n, 32)
	if err != nil {
		t.Fatal(err)
	}
	h := hmac.New(sha256.New, salted)
	h.Write([]byte("Client Key"))
	sum := sha256.Sum256(h.Sum(nil))
	return base64.StdEncoding.EncodeToString(sum[:])
}
