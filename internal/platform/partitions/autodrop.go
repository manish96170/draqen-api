package partitions

import "strings"

// EnvAutoDrop is the operator setting of the drop job: deploy configuration of the owner job, not a database value (no runtime role can write it and no new privilege
// exists). Unset or "on" drops expired partitions after the alert window; "off" turns every drop off (partitions are still created); anything else fails closed.
const EnvAutoDrop = "DRAQEN_PARTITION_AUTODROP"

// ErrBadAutoDrop: the setting holds neither on nor off. No partition is dropped.
var ErrBadAutoDrop = &Coded{Code: "partition_autodrop_invalid"}

// ParseAutoDrop reads the raw value of EnvAutoDrop: "" and "on" are true, "off" is false, anything else is ErrBadAutoDrop (and false).
func ParseAutoDrop(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "on":
		return true, nil
	case "off":
		return false, nil
	}
	return false, &Coded{Code: ErrBadAutoDrop.Code, Msg: EnvAutoDrop + " must be on or off"}
}
