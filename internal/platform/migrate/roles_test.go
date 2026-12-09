package migrate

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func okParams() RolesParams {
	return RolesParams{DSN: "postgres://boot@127.0.0.1/draqen", Refs: map[string]string{"draqen_app": "env:DRAQEN_APP_PW", "draqen_system": "file:/run/secrets/sys"},
		Resolve: func(context.Context, string) (string, error) { return "x", nil }}
}

func TestRolesValidateRefusesBadInputBeforeAnyConnection(t *testing.T) {
	cases := map[string]func(*RolesParams){
		"no dsn":         func(p *RolesParams) { p.DSN = "" },
		"unknown role":   func(p *RolesParams) { p.Refs["draqen_owner"] = "env:X" },
		"definer role":   func(p *RolesParams) { p.Refs["draqen_definer"] = "env:X" },
		"injection role": func(p *RolesParams) { p.Refs[`draqen_app"; DROP ROLE x; --`] = "env:X" },
		"a value":        func(p *RolesParams) { p.Refs["draqen_app"] = "hunter2hunter2hunter2" },
		"no resolver":    func(p *RolesParams) { p.Resolve = nil },
		"iam":            func(p *RolesParams) { p.IAM = true },
	}
	for name, mut := range cases {
		p := okParams()
		mut(&p)
		err := Roles(context.Background(), p)
		var re *RolesError
		if !errors.As(err, &re) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: %v", name, err)
		}
	}
	p := okParams()
	p.IAM = true
	if err := Roles(context.Background(), p); !errors.Is(err, ErrRolesIAM) {
		t.Errorf("iam: %v", err)
	}
}

func TestPasswordPolicyAndVerifierShape(t *testing.T) {
	for pw, want := range map[string]bool{"": false, "short": false, strings.Repeat("a", 15): false, "abcdefghijklmnop": true, strings.Repeat("a", 16): false,
		strings.Repeat("a", 257): false, "caf\u00e9-caf\u00e9-caf\u00e9-caf\u00e9": false, "tab\there-and-more-chars": false, "with space but long enough": true} {
		if passwordOK(pw) != want {
			t.Errorf("%q: want %v", pw, want)
		}
	}
	v, err := scramVerifier(strings.Repeat("p", 20))
	if err != nil || !verifierPattern.MatchString(v) || strings.Contains(v, "ppp") {
		t.Fatalf("%q %v", v, err)
	}
	if v2, _ := scramVerifier(strings.Repeat("p", 20)); v2 == v {
		t.Fatal("the salt must be random")
	}
	if verifierPattern.MatchString("SCRAM-SHA-256$4096:a$b:c'; DROP ROLE x; --") {
		t.Fatal("the pattern lets a quote through")
	}
}

func TestResolverFailureAndPolicyErrorsNeverEchoTheSecret(t *testing.T) {
	const secret = "s3cr3t-value-that-must-not-leak"
	p := okParams()
	p.Resolve = func(context.Context, string) (string, error) {
		return "", errors.New("lookup of " + secret + " failed")
	}
	_, err := p.verifiers(context.Background())
	if err == nil || strings.Contains(err.Error(), secret) || errors.Unwrap(err) != nil {
		t.Fatalf("%v", err)
	}
	p.Resolve = func(context.Context, string) (string, error) { return secret[:10], nil }
	if _, err = p.verifiers(context.Background()); err == nil || strings.Contains(err.Error(), secret[:10]) {
		t.Fatalf("%v", err)
	}
}

func TestParseRefsAcceptsReferencesOnly(t *testing.T) {
	m, err := ParseRefs("draqen_app=env:DRAQEN_A_PW, draqen_system=file:/run/s/sys,draqen_worker=sm:arn:aws:secretsmanager:r:1:secret:n")
	if err != nil || len(m) != 3 {
		t.Fatalf("%v %v", m, err)
	}
	for _, bad := range []string{"draqen_app=plainPassword123456", "draqen_app", "x=env:A", "draqen_app=env:A,draqen_app=env:B", "draqen_app=env:A b"} {
		if _, err := ParseRefs(bad); err == nil || strings.Contains(err.Error(), "plainPassword") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestPlanListsStepsWithoutSecretsOrConnection(t *testing.T) {
	p := okParams()
	var out bytes.Buffer
	if err := printRolesPlan(p, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"draqen_app from env:DRAQEN_APP_PW", "draqen_system from file:/run/secrets/sys", "NOBYPASSRLS", "advisory lock"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("plan lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "boot@") {
		t.Error("the plan prints the DSN")
	}
}

func TestCLIBootstrapFlagsBelongToUpAndPlanOpensNothing(t *testing.T) {
	opened := false
	env := map[string]string{"DB_BOOTSTRAP_DSN": "postgres://boot@127.0.0.1/d", "DRAQEN_ROLE_SECRET_REFS": "draqen_app=env:DRAQEN_APP_PW"}
	c := CLI{Getenv: func(k string) string { return env[k] }, Out: &bytes.Buffer{},
		Open: func(context.Context, string) (store, func(), error) {
			opened = true
			return nil, func() {}, errors.New("no")
		}}
	for _, args := range [][]string{{"status", "-bootstrap"}, {"repair", "-bootstrap-plan"}, {"partitions", "-roles-script", "x"}} {
		if err := c.Run(context.Background(), args); !errors.Is(err, ErrUsage) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if err := c.Run(context.Background(), []string{"up", "-bootstrap-plan"}); err != nil || opened {
		t.Fatalf("plan: %v opened=%v", err, opened)
	}
	env["DRAQEN_ROLE_SECRET_REFS"] = "draqen_app=notareference-just-a-password"
	if err := c.Run(context.Background(), []string{"up", "-bootstrap-plan"}); err == nil || strings.Contains(err.Error(), "notareference") {
		t.Fatalf("bad refs: %v", err)
	}
}
