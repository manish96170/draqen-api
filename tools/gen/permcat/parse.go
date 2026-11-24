package main

import "github.com/manish96170/draqen-api/tools/gen/internal/vocab"

// Decoding lives in tools/gen/internal/vocab (U76); this command only classifies and emits.
type (
	Atom        = vocab.Atom
	Entitlement = vocab.Entitlement
	Catalog     = vocab.Catalog
	parseError  = vocab.ParseError
)

// Roles are the 12 built-in role codes in grant-matrix order.
var Roles = vocab.Roles

var parse = vocab.ParsePermissions
