package main

// F14 (customers.yaml): operations whose permission text names several atoms keep the first one in x-permissions and the others in a comment.
// getCustomer: customer.org.read is an alternative (ANY of) for a customer-type actor; updateCustomer: customer.financial.edit is needed by body value;
// the other four need both atoms (ALL of). The handlers check them. Same open convention as issues.yaml and kb.yaml (PASTE-LOG/customers.md).
func init() {
	for _, op := range []string{
		"getCustomer", "updateCustomer", "listCustomerTickets", "linkCustomerProject", "batchUpsertCustomers", "linkRequestToIssue",
	} {
		firstAtomOnly[op] = true
	}
}
