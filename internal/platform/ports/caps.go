package ports

import (
	"fmt"
	"sort"
)

// Cap names one capability flag or limit, for example "presign_post" or "max_batch". Each port package declares its closed list as
// constants and returns it from KnownCaps.
type Cap string

// Caps is what an adapter reports (portability.md 3.2): Flags are booleans, Limits are numbers (bytes, seconds or counts).
// A flag absent from the map is false; a limit absent from the map is "not declared", never zero. Adapters return a Clone.
type Caps struct {
	Flags  map[Cap]bool
	Limits map[Cap]int64
}

// NewCaps builds Caps with the listed flags set to true and a copy of limits.
func NewCaps(flags []Cap, limits map[Cap]int64) Caps {
	c := Caps{Flags: map[Cap]bool{}, Limits: map[Cap]int64{}}
	for _, f := range flags {
		c.Flags[f] = true
	}
	for k, v := range limits {
		c.Limits[k] = v
	}
	return c
}

// Has reports whether the flag is set. The zero Caps has no flag.
func (c Caps) Has(f Cap) bool { return c.Flags[f] }

// Limit returns the declared limit and whether it was declared.
func (c Caps) Limit(l Cap) (int64, bool) { v, ok := c.Limits[l]; return v, ok }

// Clone returns a deep copy, so a caller cannot mutate the adapter's state.
func (c Caps) Clone() Caps {
	out := Caps{Flags: make(map[Cap]bool, len(c.Flags)), Limits: make(map[Cap]int64, len(c.Limits))}
	for k, v := range c.Flags {
		out.Flags[k] = v
	}
	for k, v := range c.Limits {
		out.Limits[k] = v
	}
	return out
}

// Require returns an ErrUnsupported error naming the first missing flag, or nil. port and op name the caller for the message.
func (c Caps) Require(port, op string, flags ...Cap) error {
	for _, f := range flags {
		if !c.Flags[f] {
			return &Error{Kind: KindUnsupported, Port: port, Op: op, Detail: "capability " + string(f)}
		}
	}
	return nil
}

// Validate fails closed: a flag outside flags, a limit outside limits (so a name of the other kind is rejected too), and any negative
// limit are errors. Each port declares its flag list and its limit list separately.
func (c Caps) Validate(flags, limits []Cap) error {
	okF := make(map[Cap]bool, len(flags))
	for _, k := range flags {
		okF[k] = true
	}
	okL := make(map[Cap]bool, len(limits))
	for _, k := range limits {
		okL[k] = true
	}
	var bad []string
	for k := range c.Flags {
		if !okF[k] {
			bad = append(bad, "flag "+string(k))
		}
	}
	for k, v := range c.Limits {
		if !okL[k] {
			bad = append(bad, "limit "+string(k))
		} else if v < 0 {
			bad = append(bad, fmt.Sprintf("negative limit %s", k))
		}
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		return &Error{Kind: KindInvalid, Port: "ports", Op: "Caps.Validate", Detail: fmt.Sprint(bad)}
	}
	return nil
}
