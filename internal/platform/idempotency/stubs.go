package idempotency

const stub = "idempotency: not implemented (F00-U17)"

// Scope returns "http:POST /v1/issues"; the credential is a separate key part.
func Scope(method, routeTemplate string) string { panic(stub) }

// ExternalScope returns "inwh:<endpoint>", "ext:<source>", "import:<job>".
func ExternalScope(kind, id string) string { panic(stub) }
