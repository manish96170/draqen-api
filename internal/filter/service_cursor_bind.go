package filter

import (
	"strings"

	"github.com/google/uuid"
)

func cursorBind(b CursorBinding) []byte {
	return []byte(strings.Join([]string{b.Workspace.String(), string(b.Entity), b.Order.Fingerprint(), string(b.Direction), b.ViewerID.String(), b.ViewID.String(), b.FilterHash}, "\x00"))
}

func validBinding(b CursorBinding) bool {
	return b.Workspace != uuid.Nil && b.Entity.Valid() && b.Order.entity == b.Entity && b.Order.trusted() && (b.Direction == Forward || b.Direction == Backward) && b.ViewerID != uuid.Nil && b.FilterHash != ""
}

func normalizeCursor(c *Cursor, o OrderSQL) bool {
	if c == nil || c.ID == uuid.Nil || c.Now.IsZero() || len(c.Data) != len(o.Cols)-1 {
		return false
	}
	for i := range c.Data {
		v, ok := o.Cols[i].Codec.decode(c.Data[i])
		if !ok || (v == nil && !o.Cols[i].NullsLast) {
			return false
		}
		c.Data[i] = v
	}
	return true
}
