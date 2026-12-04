package definition

import (
	"fmt"

	"github.com/manish96170/draqen-api/internal/rules"
)

// checkLimits enforces the nesting depth (RULE-7) and the number of action nodes including nested ones (RULE-9).
// The size limit is checked on the raw bytes and the step count by the schema.
func checkLimits(d rules.Definition) error {
	actions := 0
	return Walk(d.Steps, func(v Visit) error {
		if v.Node.Kind != rules.KindAction {
			return nil
		}
		if actions++; actions > MaxActions {
			return &Error{Code: CodeActions, Path: v.Path, Detail: fmt.Sprintf("more than %d action nodes", MaxActions)}
		}
		return nil
	})
}
