package migrate

import (
	"flag"
	"fmt"
	"io"
)

// rolesFlags are the flags of `migrate up` that bring in the roles bootstrap (F27-I02).
type rolesFlags struct {
	run, plan bool
	script    string
}

// rolesParams reads the bootstrap input from the environment: DB_BOOTSTRAP_DSN (the CREATEROLE principal), DRAQEN_ROLE_SECRET_REFS (references only)
// and DB_AUTH. A password is never a flag or a variable of this command.
func (c CLI) rolesParams(getenv func(string) string, f rolesFlags) (*RolesParams, error) {
	refs, err := ParseRefs(getenv("DRAQEN_ROLE_SECRET_REFS"))
	if err != nil {
		return nil, err
	}
	return &RolesParams{DSN: getenv("DB_BOOTSTRAP_DSN"), ScriptPath: f.script, Refs: refs, Resolve: DefaultResolver(getenv),
		IAM: getenv("DB_AUTH") == "iam", Verify: c.Verify}, nil
}

// printRolesPlan is `migrate up -bootstrap-plan`: the steps, no connection, no secret.
func printRolesPlan(p RolesParams, out io.Writer) error {
	steps, err := RolesPlan(p)
	for i, s := range steps {
		_, _ = fmt.Fprintf(out, "bootstrap plan %d: %s\n", i+1, s)
	}
	return err
}

// planOrErr ends a run that only plans (or whose bootstrap input is invalid) before any connection.
func planOrErr(p *RolesParams, err error, out io.Writer) error {
	if err != nil {
		return err
	}
	return printRolesPlan(*p, out)
}

func (f *rolesFlags) register(fl *flag.FlagSet) {
	fl.BoolVar(&f.run, "bootstrap", false, "run the roles bootstrap before the migrations (up only)")
	fl.BoolVar(&f.plan, "bootstrap-plan", false, "print the roles bootstrap plan and stop (up only; no connection)")
	fl.StringVar(&f.script, "roles-script", "", "roles script (default "+DefaultRolesScript+")")
}
