package customers

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// evContractValues is the audit action of the before/after payload row; customer.contract_updated (the event) keeps its own value-free audit row.
const evContractValues = "customer.contract_values"

var contractFields = []string{"contract_plan", "contract_start", "contract_end", "arr_cents", "currency"}

func contractChanged(changed []string) bool {
	return slices.ContainsFunc(changed, func(n string) bool { return slices.Contains(contractFields, n) })
}

// contractValues are the financial columns of a row as the before or after of an audit payload.
func contractValues(c Customer) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"arr_cents": c.ARRCents, "currency": c.Currency, "contract_plan": c.ContractPlan, "contract_start": c.ContractStart,
		"contract_end": c.ContractEnd})
	return b
}

// auditContract writes the values of a contract, ARR or currency change through the platform's audit payload writer (F14 5.1: the event
// customer.contract_updated carries no value, the audit row carries before and after). The values live in audit_payloads only; the audit_log
// metadata holds the category. It runs before the first Emit (lock order: audit.write is step 6).
func auditContract(ctx context.Context, tx db.Tx, old, c Customer, changed []string) error {
	if !contractChanged(changed) {
		return nil
	}
	_, err := audit.WritePayload(ctx, tx, audit.Entry{Action: evContractValues, Level: "log", Outcome: "success", TargetType: EntityType, TargetID: c.ID,
		Meta: map[string]any{"category": "data"}, Before: contractValues(old), After: contractValues(c)})
	return err
}
