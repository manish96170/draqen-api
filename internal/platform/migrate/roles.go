package migrate

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
)

// DefaultRolesScript is the cluster role script of F00-U58, next to db/migrations in the image.
const DefaultRolesScript = "deploy/sql/draqen_roles.sql"

// LoginRoles are the only roles whose credentials the bootstrap sets (the LOGIN roles of deploy/sql/draqen_roles.sql). The set is fixed: a role name
// from configuration is only ever looked up here, never spliced into SQL.
var LoginRoles = []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_instance"}

// Resolver turns a secret reference (a name or an ARN, never a value) into the secret. The caller supplies it (Secrets Manager in the Lambda,
// DefaultResolver for env: and file: references on a workstation).
type Resolver func(ctx context.Context, ref string) (string, error)

// RolesParams is one run of the roles bootstrap (F27-I02): the CREATEROLE principal runs the roles script, then the login roles get their credentials.
type RolesParams struct {
	DSN        string                                       // the direct DSN of the bootstrap principal (CREATEROLE, or draqen_owner on Neon); never a runtime role
	ScriptPath string                                       // empty means DefaultRolesScript
	Refs       map[string]string                            // login role to secret reference; a role without one keeps its credentials
	Resolve    Resolver                                     // required when Refs is not empty
	IAM        bool                                         // DB_AUTH=iam: refused until the role audit accepts rds_iam (see ErrRolesIAM)
	LockWait   time.Duration                                // zero means DefaultLockWait
	Verify     func(ctx context.Context, c *pgx.Conn) error // run last on the bootstrap connection (db.AssertRoles, wired by cmd/dq)
}

// Roles runs the bootstrap. Order: validate and resolve every secret (nothing touches the database yet), connect, check the principal, take the advisory
// lock, run the script, set the credentials in one transaction, verify. Rerunning it changes nothing but the password salts. Errors are *RolesError.
func Roles(ctx context.Context, p RolesParams) error {
	if err := p.validate(); err != nil {
		return err
	}
	script, err := os.ReadFile(p.script())
	if err != nil {
		return rolesErr("script", "the roles script cannot be read", nil)
	}
	verifiers, err := p.verifiers(ctx)
	if err != nil {
		return err
	}
	conn, err := dialBootstrap(ctx, p.DSN)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	release, err := lockRoles(ctx, conn, p.LockWait)
	if err != nil {
		return err
	}
	defer release()
	if err := runScript(ctx, conn, string(script)); err != nil {
		return err
	}
	if err := setPasswords(ctx, conn, verifiers); err != nil {
		return err
	}
	if p.Verify != nil {
		if err := p.Verify(ctx, conn); err != nil {
			return rolesErr("verify", "the role check after the bootstrap failed", err)
		}
	}
	return nil
}

func (p RolesParams) script() string {
	if p.ScriptPath == "" {
		return DefaultRolesScript
	}
	return p.ScriptPath
}

func (p RolesParams) validate() error {
	switch {
	case p.DSN == "":
		return rolesErr("params", "DB_BOOTSTRAP_DSN is required (the direct DSN of the CREATEROLE principal)", nil)
	case p.IAM:
		return rolesErr(CodeIAM, "DB_AUTH=iam needs rds_iam on the login roles, which the role audit of F00-U58 refuses (owner decision pending)", nil)
	case len(p.Refs) > 0 && p.Resolve == nil:
		return rolesErr("params", "secret references need a resolver", nil)
	}
	for role, ref := range p.Refs {
		if !isLoginRole(role) {
			return rolesErr("params", "a secret reference names a role outside the login set", nil)
		}
		if !refPattern.MatchString(ref) || !refAllowed(ref) {
			return rolesErr("params", "a secret reference of role "+role+" is not scheme:name (env: names must start with DRAQEN_ or DQ_)", nil)
		}
	}
	return nil
}

// ErrRolesIAM is matched by errors.Is for the DB_AUTH=iam refusal.
var ErrRolesIAM = errors.New("migrate: roles bootstrap: iam-unsupported")

// RolesError is a failure of the roles bootstrap. Code and Detail are fixed text or role names and SQLSTATEs: never a DSN, a reference value or a
// secret, and the cause of a step that handles a password is dropped.
type RolesError struct {
	Code, Detail string
	cause        error
}

// Error codes of RolesError.
const (
	CodeIAM = "iam-unsupported"
)

func (e *RolesError) Error() string   { return "migrate: roles bootstrap " + e.Code + ": " + e.Detail }
func (e *RolesError) Unwrap() error   { return e.cause }
func (e *RolesError) Is(t error) bool { return t == ErrRolesIAM && e.Code == CodeIAM }

func rolesErr(code, detail string, cause error) *RolesError {
	return &RolesError{Code: code, Detail: detail, cause: cause}
}
