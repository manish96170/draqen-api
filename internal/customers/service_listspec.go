package customers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"
)

// cursorPurpose is the HKDF purpose of the customer list cursors (a cursor of another list never verifies here).
const cursorPurpose = "customers.list"

// sortKeys are the order_by values of the contract. Each is served by an ix_customers_* index: name by (lower(name), id) (the id runs the same way as
// the key), the others by the index of their natural direction; the opposite direction is the backward scan (id reversed) or, for the three nullable
// keys, which sort nulls last both ways, a second index. arr_base_cents is financial (RULE-3).
type sortKey struct {
	expr, cast          string
	nullable, financial bool
	idFollowsKey        bool
}

var sortKeys = map[string]sortKey{
	"name":             {expr: "lower(c.name)", cast: "text", idFollowsKey: true},
	"arr_base_cents":   {expr: "c.arr_base_cents", cast: "bigint", nullable: true, financial: true},
	"last_activity_at": {expr: "c.last_activity_at", cast: "timestamptz", nullable: true},
	"open_issue_count": {expr: "c.open_issue_count", cast: "int"},
	"health_score":     {expr: "c.health_score", cast: "smallint", nullable: true},
	"created_at":       {expr: "c.created_at", cast: "timestamptz"},
}

// naturalDesc: the sorts whose index runs descending (arr, activity, open issues and created_at); name and health_score run ascending.
var naturalDesc = map[string]bool{"arr_base_cents": true, "last_activity_at": true, "open_issue_count": true, "created_at": true}

// orderOf builds the Order of an order_by and order_dir.
func orderOf(by, dir string) (Order, bool) {
	k, ok := sortKeys[by]
	if !ok || dir != "asc" && dir != "desc" {
		return Order{}, false
	}
	desc := dir == "desc"
	o := Order{Name: by, Expr: k.expr, Cast: k.cast, Desc: desc, Nullable: k.nullable, Financial: k.financial}
	switch {
	case k.idFollowsKey:
		o.IDDesc = desc
	case k.nullable:
		o.IDDesc = false // each direction has its own index with the id ascending
	default:
		o.IDDesc = desc != naturalDesc[by] // the backward scan of the natural index reverses the id too
	}
	return o, true
}

// cursorBody is the whole sealed payload: the id of the last row. The sort value is NEVER in the cursor (a cursor is signed, not encrypted, and
// shows up in URLs and logs); the store reads it from that row inside the page's transaction, under RLS and the actor's visibility.
type cursorBody struct {
	I uuid.UUID `json:"i"`
}

// bindOf is what a cursor is valid for: the workspace, the ACTOR (user and member type), the order and direction, the archived switch and the
// filters, so another actor, another sort or another filter never replays it.
func bindOf(actor string, ws uuid.UUID, q ListQuery) []byte {
	f := q.Filter
	slices.Sort(f.Statuses)
	slices.Sort(f.HealthBands)
	h := sha256.Sum256([]byte(fmt.Sprintf("%v|%v|%v|%v|%q|%t", f.Statuses, f.TierIDs, f.OwnerIDs, f.HealthBands, f.Q, q.IncludeArchived)))
	return []byte(fmt.Sprintf("%s|%s|%s|%s|%s", ws, actor, q.OrderBy, q.OrderDir, hex.EncodeToString(h[:8])))
}

func sealBody(c Cursor) []byte {
	b, _ := json.Marshal(cursorBody{I: c.ID})
	return b
}

// specOf validates a ListQuery: page size, order, enums and lengths.
func specOf(q ListQuery) (ListSpec, error) {
	var f fields
	n := q.First
	switch {
	case n == 0:
		n = DefaultPageSize
	case n < 0 || n > MaxPageSize:
		f.add("first", "invalid", "Between 1 and 250.")
	}
	if q.OrderBy == "" {
		q.OrderBy = "name"
	}
	if q.OrderDir == "" {
		q.OrderDir = "asc"
	}
	o, ok := orderOf(q.OrderBy, q.OrderDir)
	if !ok {
		f.add("order_by", "invalid", "Unknown order.")
	}
	fl := q.Filter
	for _, st := range fl.Statuses {
		if st != StatusProspect && st != StatusActive && st != StatusChurned && st != StatusArchived {
			f.add("status", "invalid", "Unknown status.")
		}
	}
	for _, b := range fl.HealthBands {
		if b != "good" && b != "watch" && b != "at_risk" {
			f.add("health_band", "invalid", "Unknown band.")
		}
	}
	if len([]rune(fl.Q)) > MaxQueryLen {
		f.add("q", "too_long", "At most 100 characters.")
	}
	if err := f.err(); err != nil {
		return ListSpec{}, err
	}
	return ListSpec{Query: q, Order: o, Limit: n + 1}, nil
}
