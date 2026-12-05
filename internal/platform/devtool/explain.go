package devtool

import (
	"context"
	"fmt"
)

// ExplainRequest is one `dq explain-authz` call.
type ExplainRequest struct {
	User  string
	Atom  string
	Scope string
}

// ExplainFunc prints authz.Explain for the request (dev only).
type ExplainFunc func(ctx context.Context, r ExplainRequest) error

// explain is dev only: guardStage refuses it outside dev, local and test. The explanation comes from the authz engine, which needs the dev
// database; without an injected ExplainFunc the command is an open item.
func (e Env) explain(ctx context.Context, args []string) error {
	fs := e.flags("explain-authz")
	user := fs.String("user", "", "user id (uuid)")
	atom := fs.String("atom", "", "permission atom, for example issues.read")
	scope := fs.String("scope", "", "scope, for example workspace or project:<id>")
	if err := e.parse(fs, args); err != nil {
		return err
	}
	if *user == "" || *atom == "" || *scope == "" {
		return fmt.Errorf("%w: --user, --atom and --scope are required", ErrUsage)
	}
	if err := e.guardStage("explain-authz"); err != nil {
		return err
	}
	if e.Explain == nil {
		return fmt.Errorf("%w: the dev authz engine is not wired into dq yet", ErrOpen)
	}
	return e.Explain(ctx, ExplainRequest{User: *user, Atom: *atom, Scope: *scope})
}
