package fieldcfg

import "errors"

// ErrUnknownField is returned for a field reference that is neither a built-in nor a live custom field: the required_fields gate fails closed.
var ErrUnknownField = errors.New("fieldcfg: unknown field")
