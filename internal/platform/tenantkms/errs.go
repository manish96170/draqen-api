package tenantkms

import (
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

// safe wraps a dependency error in a new *ports.Error that prints only kind, port and op. A typed error anywhere in the chain
// contributes its Kind but never its text; the original stays reachable through Unwrap only.
func safe(op string, err error) error {
	if err == nil {
		return nil
	}
	kind := ports.KindUnavailable
	var e *ports.Error
	if errors.As(err, &e) {
		kind = e.Kind
	}
	return &ports.Error{Kind: kind, Port: "tenantkms", Op: op, Cause: err}
}
