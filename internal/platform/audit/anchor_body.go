package audit

import (
	"bytes"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// anchorBody is the object stored for an anchor (06 12.3): {v:1, workspace_id, seq_from, seq_to, root_hash, anchored_at, prev_anchor_hash} as
// RFC 8785 canonical JSON, so the verifier rebuilds it byte for byte from the row. prev_anchor_hash is the sha256 of the previous anchor's body.
func anchorBody(a anchorRow) ([]byte, error) {
	var b bytes.Buffer
	err := canonJSON(&b, map[string]any{
		"v": int64(1), "workspace_id": a.ws.String(), "seq_from": a.from, "seq_to": a.to, "root_hash": hexOrNil(a.root),
		"anchored_at": tsString(a.at), "prev_anchor_hash": hexOrNil(a.prev),
	}, 0)
	return b.Bytes(), err
}

// anchorKey is anchors/<workspace_id>/<yyyy>/<mm>/<dd>/<hh>.json (UTC): one anchor per workspace and hour.
func anchorKey(ws uuid.UUID, t time.Time) string {
	t = t.UTC()
	return fmt.Sprintf("anchors/%s/%04d/%02d/%02d/%02d.json", ws, t.Year(), int(t.Month()), t.Day(), t.Hour())
}
