package main

import "github.com/manish96170/draqen-api/tools/gen/internal/vocab"

// Decoding lives in tools/gen/internal/vocab (U76); this command only emits.
type (
	Event      = vocab.Event
	parseError = vocab.ParseError
)

var (
	parseEvents      = vocab.ParseEvents
	decodeVisibility = vocab.DecodeVisibility
)
