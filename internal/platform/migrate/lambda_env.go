package migrate

import (
	"context"
	"errors"
	"strings"
)

// SecretGetter reads one secret by its name (an SSM SecureString in the Lambda). It must never put the value into an error.
type SecretGetter func(ctx context.Context, name string) (string, error)

// ssmScheme is the reference scheme the Lambda resolves itself; env: and file: references keep the rules of DefaultResolver.
const ssmScheme = "ssm:"

// LambdaDepsFromEnv builds the dependencies of the migrate Lambda from its environment: DB_MIGRATE_DSN or DB_MIGRATE_DSN_SSM (the migrate role),
// DB_BOOTSTRAP_DSN or DB_BOOTSTRAP_DSN_SSM (the CREATEROLE principal, read only by the roles action), DRAQEN_ROLE_SECRET_REFS (references, `ssm:/name`
// resolved with secret), DB_AUTH, APP_RELEASE or RELEASE. Nothing is read from the store here: every secret is read when an action asks for it. A
// malformed reference list is an error before any action runs.
func LambdaDepsFromEnv(getenv func(string) string, secret SecretGetter) (LambdaDeps, error) {
	refs, err := ParseRefs(getenv("DRAQEN_ROLE_SECRET_REFS"))
	if err != nil {
		return LambdaDeps{}, err
	}
	base := DefaultResolver(getenv)
	d := LambdaDeps{
		DSN:          dsnSource(getenv, "DB_MIGRATE_DSN", secret),
		BootstrapDSN: dsnSource(getenv, "DB_BOOTSTRAP_DSN", secret),
		Release:      ReleaseFromEnv(getenv),
		Refs:         refs,
		IAM:          getenv("DB_AUTH") == "iam",
		Resolve: func(ctx context.Context, ref string) (string, error) {
			if name, ok := strings.CutPrefix(ref, ssmScheme); ok && secret != nil {
				return secret(ctx, name)
			}
			return base(ctx, ref)
		},
	}
	if getenv("DB_BOOTSTRAP_DSN") == "" && getenv("DB_BOOTSTRAP_DSN_SSM") == "" {
		d.BootstrapDSN = nil
	}
	return d, nil
}

// dsnSource returns the DSN reader of one variable family: NAME (direct) or NAME_SSM (a parameter name), not both.
func dsnSource(getenv func(string) string, name string, secret SecretGetter) func(context.Context) (string, error) {
	direct, ref := strings.TrimSpace(getenv(name)), strings.TrimSpace(getenv(name+"_SSM"))
	return func(ctx context.Context) (string, error) {
		switch {
		case direct != "" && ref != "":
			return "", errors.New("set only one of " + name + " and " + name + "_SSM")
		case direct != "":
			return direct, nil
		case ref == "" || secret == nil:
			return "", errors.New(name + " is not set")
		}
		return secret(ctx, ref)
	}
}
