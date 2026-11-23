package router_test

import "github.com/manish96170/draqen-api/internal/platform/router"

var authRoutes = []router.Route{
	{Method: "GET", Pattern: "/v1/things", OperationID: "listThings", Auth: "bearer"},
	{Method: "POST", Pattern: "/v1/things", OperationID: "createThing", Auth: "bearer"},
	{Method: "GET", Pattern: "/v1/health", OperationID: "health", Auth: "public"},
	{Method: "GET", Pattern: "/v1/billing", OperationID: "billing", Auth: "bearer"},
	{Method: "GET", Pattern: "/v1/admin", OperationID: "admin", Auth: "instance"},
	{Method: "POST", Pattern: "/v1/hook", OperationID: "hook", Auth: "signed"},
	{Method: "GET", Pattern: "/v1/odd", OperationID: "odd", Auth: "weird"},
	{Method: "GET", Pattern: "/mcp", OperationID: "mcp", Auth: "bearer"},
	{Method: "POST", Pattern: "/v1/oauth/revoke", OperationID: "revoke", Auth: "bearer"},
	{Method: "GET", Pattern: "/explorer/app", OperationID: "explorerApp", Auth: "bearer"},
	{Method: "POST", Pattern: "/v1/secrets", OperationID: "mintSecret", Auth: "bearer"},
	{Method: "POST", Pattern: "/v1/explorer-tokens", OperationID: "createExplorerToken", Auth: "bearer"},
	{Method: "POST", Pattern: "/v1/webhooks/in/{id}", OperationID: "hookIn", Auth: "bearer"},
}
