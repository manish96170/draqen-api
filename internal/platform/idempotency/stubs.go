package idempotency

import (
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

const stub = "idempotency: not implemented (F00-U17)"

// NewPostgres is the idempotency_keys store (06 9.4) with lease columns claimed_by/claimed_until/generation added by F00-U17.
func NewPostgres(d db.DB, clk clock.Clock, opts Options) Store { panic(stub) }

// Scope returns "http:POST /v1/issues"; the credential is a separate key part.
func Scope(method, routeTemplate string) string { panic(stub) }

// ExternalScope returns "inwh:<endpoint>", "ext:<source>", "import:<job>".
func ExternalScope(kind, id string) string { panic(stub) }
