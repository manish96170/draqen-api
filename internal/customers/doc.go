// Package customers implements customers.
//
// Owner feature: F14 (docs/features/F14-*.md). Contract: contract/customers.yaml.
// Public interface: ports.go (other modules call only this; never another module's repo).
// File naming: handler_<op>.go (<= 80 lines), service_<op>.go, repo_<op>.go, <op>_test.go.
//
// F14-U-04 is the customer aggregate: Create, Get, List and Update (createCustomer, getCustomer, listCustomers, updateCustomer). A writer runs in one
// tenant transaction of the actor's workspace and emits its customer.* events in it with the authenticated actor. Readers go through the platform
// visibility composer (entity customer, atom customer.read). Financial fields (arr, arr_base, contract_*) exist only in the staff-with-financial view:
// the stripped view is a separate struct that has no such keys. The customer-type ceiling is enforced here: a customer or guest actor gets 403
// before any query (the own-organisation projection CustomerPublic belongs to the /v1/me handlers).
//
// Not in this package: HTTP handlers (the contract is designed), the Idempotency-Key replay (middleware), the filter-AST compiler, include=, archive,
// restore, delete, merge, domains, contacts, tiers, FX rebase jobs and health.
package customers
