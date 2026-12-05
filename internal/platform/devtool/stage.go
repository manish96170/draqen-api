package devtool

import "fmt"

// guardStage refuses a destructive command (dev --reset, up --down, seed, explain-authz) unless STAGE is dev, local or test. An unset
// STAGE counts as dev, like the server.
func (e Env) guardStage(what string) error {
	st := e.Getenv("STAGE")
	switch st {
	case "", "dev", "local", "test":
		return nil
	}
	return fmt.Errorf("%s refused: STAGE=%s (allowed: dev, local, test)", what, st)
}
