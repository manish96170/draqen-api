package article

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// spec validates the query: page size, order, enums and lengths.
func (s *Service) spec(ctx context.Context, q ListQuery) (ListSpec, error) {
	var f fields
	n := q.First
	switch {
	case n == 0:
		n = DefaultPageSize
	case n < 0 || n > MaxPageSize:
		f.add("first", "invalid", "Between 1 and 250.")
	}
	if q.OrderBy == "" {
		q.OrderBy = "updated_at"
	}
	o, ok := orders[q.OrderBy]
	if !ok {
		f.add("order_by", "invalid", "Unknown order.")
	}
	for _, st := range q.Statuses {
		if st != kb.StatusDraft && st != kb.StatusInReview && st != kb.StatusPublished && st != kb.StatusArchived {
			f.add("status", "invalid", "Unknown status.")
		}
	}
	if q.Audience != "" && !q.Audience.Valid() {
		f.add("audience", "invalid", "Unknown audience.")
	}
	enum(&f, "draft_state", q.DraftState, "none", "draft", "in_review", "approved", "changes_requested")
	enum(&f, "review_due", q.ReviewDue, "overdue", "next_30d")
	if len(q.Q) > MaxQueryLen || len(q.Tag) > 255 || len(q.Language) > MaxLanguageLen || len(q.NeedsTranslationTo) > 255 {
		f.add("q", "too_long", "Too long.")
	}
	if err := f.err(); err != nil {
		return ListSpec{}, err
	}
	return ListSpec{Query: q, Order: o, Limit: n + 1, Now: clock.From(ctx).Now()}, nil
}

func enum(f *fields, path, v string, allowed ...string) {
	if v == "" {
		return
	}
	for _, a := range allowed {
		if v == a {
			return
		}
	}
	f.add(path, "invalid", "Unknown value.")
}

type cursorBody struct {
	S string    `json:"s"`
	I uuid.UUID `json:"i"`
}

// bindOf is what a cursor is valid for: the workspace, the ACTOR (user id, customer and tier), the viewer class, the order and the filters,
// so another actor of the same class never replays it.
func bindOf(ws uuid.UUID, w viewer, spec ListSpec) []byte {
	q := spec.Query
	q.First, q.After = 0, ""
	h := sha256.Sum256([]byte(fmt.Sprintf("%+v", q)))
	cust, tier := "", ""
	if w.v.CustomerID != nil {
		cust = w.v.CustomerID.String()
	}
	if w.v.TierID != nil {
		tier = w.v.TierID.String()
	}
	return []byte(fmt.Sprintf("%s|%s|%s|%s|%s|%t|%t|%s|%s", ws, w.v.UserID, w.v.MemberType, cust, tier, w.author, w.v.CanReadInternal, spec.Order.Name,
		hex.EncodeToString(h[:8])))
}

func (s *Service) open(token string, bind []byte) (*Cursor, error) {
	if token == "" {
		return nil, nil
	}
	if s.ring == nil {
		return nil, ErrNoCursorKey
	}
	raw, err := s.ring.Open(cursorPurpose, bind, token)
	var c cursorBody
	if err != nil || json.Unmarshal(raw, &c) != nil || c.I == uuid.Nil {
		return nil, BadCursor()
	}
	return &Cursor{Sort: c.S, ID: c.I}, nil
}

func (s *Service) page(rows []Summary, sorts []string, spec ListSpec, bind []byte) (Page, error) {
	n := spec.Limit - 1
	var p Page
	if len(rows) > n {
		rows, sorts, p.HasNext = rows[:n], sorts[:n], true
	}
	p.Nodes = rows
	if len(rows) == 0 {
		return p, nil
	}
	if s.ring == nil {
		return p, ErrNoCursorKey
	}
	b, _ := json.Marshal(cursorBody{S: sorts[len(rows)-1], I: rows[len(rows)-1].ID})
	tok, err := s.ring.Seal(cursorPurpose, bind, b)
	p.EndCursor = tok
	return p, err
}
