package events

import "github.com/manish96170/draqen-api/internal/platform/db"

// nilDB embeds the interface: any call panics, so a test that reaches the database fails loudly.
type nilDB struct{ db.DB }
