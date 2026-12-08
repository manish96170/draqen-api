// Package ruleshttp serves the HTTP operations of F18. Handlers take the request the router already authenticated, authorised
// (x-permissions) and gated on the entitlement (x-entitlement); they hold no authorization logic of their own.
package ruleshttp
