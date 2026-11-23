package testkit

import (
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/aiprov"
	"github.com/manish96170/draqen-api/internal/platform/ports/keybox"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
	"github.com/manish96170/draqen-api/internal/platform/ports/pushfan"
	"github.com/manish96170/draqen-api/internal/platform/ports/secretstore"
)

// The in-memory fakes of the ports live next to their ports (ports/<name>/fake.go, F27-I47); these assertions pin them for the inventory.
var (
	_ ports.Adapter     = (*objectstore.Fake)(nil)
	_ objectstore.Store = (*objectstore.Fake)(nil)
	_ keybox.Box        = (*keybox.Fake)(nil)
	_ secretstore.Store = (*secretstore.Fake)(nil)
	_ pushfan.Hub       = (*pushfan.Fake)(nil)
	_ aiprov.Provider   = (*aiprov.Fake)(nil)
)
