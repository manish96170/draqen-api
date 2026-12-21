package customers

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// notesPurpose is the HKDF purpose of the note cursors (a cursor of another list never verifies here).
const notesPurpose = "customers.notes"

// noteCursor is the whole sealed payload of a note page: the last row's id and its position at the time of the page (pinned flag, created_at). Notes are
// internal-only, the token is signed and bound to the workspace, the customer and the whole principal, and a customer or guest never reaches this service,
// so the position discloses nothing to its holder.
//
// Semantics, exactly: the cursor is a keyset position, NOT a snapshot. A page sequence is consistent while the pin state of the notes is unchanged.
// With concurrent pin changes: (a) the boundary note, if it was unpinned after its page, sorts below its old position and is returned again on a later
// page (a repeat); (b) a note that was pinned after the boundary was passed, sorts above it and is not returned by the rest of the sequence (a skip of
// that note); (c) no note is lost from the list itself, a fresh listing always has every live note once. Deleted notes are simply absent.
type noteCursor struct {
	I uuid.UUID `json:"i"`
	P bool      `json:"p"`
	T int64     `json:"t"`
}

func notesBind(actor reqctx.Actor, ws, customer uuid.UUID) []byte {
	return []byte(actorKey(actor, false) + "|" + ws.String() + "|" + customer.String())
}

// ListNotes is listNotes: pinned first, then newest first, keyset-paged. It needs customer.read on the customer (the same read decision as getCustomer: no
// grant 403, an invisible, deleted or missing customer the identical 404). The cursor holds only the id of the last note and is bound to the workspace,
// the customer and the whole principal; the sort position is read from that note inside the page's transaction.
func (s *Service) ListNotes(ctx context.Context, actor reqctx.Actor, q NoteListQuery) (out NotePage, err error) {
	ws, err := wsOf(actor)
	if err != nil {
		return out, err
	}
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	var f fields
	n := q.First
	switch {
	case n == 0:
		n = DefaultPageSize
	case n < 0 || n > MaxPageSize:
		f.add("first", "invalid", "Between 1 and 250.")
	}
	if q.Ref == "" || len(q.Ref) > 255 {
		f.add("customer_id", "invalid", "A uuid or a slug.")
	}
	if err = f.err(); err != nil {
		return out, err
	}
	err = s.db.Read(reqctx.WithActor(ctx, actor), func(ctx context.Context, tx db.Querier) error {
		c, err := s.store.Get(ctx, tx, s.vis, actor, q.Ref)
		if err != nil {
			return err
		}
		out, err = s.notesPage(ctx, tx, actor, ws, c.ID, q.After, n)
		return err
	})
	return out, err
}

func (s *Service) notesPage(ctx context.Context, tx db.Querier, actor reqctx.Actor, ws, customer uuid.UUID, token string, n int) (NotePage, error) {
	bind := notesBind(actor, ws, customer)
	var after *NotePos
	if token != "" {
		if s.opt.Ring == nil {
			return NotePage{}, ErrNoCursorKey
		}
		raw, err := s.opt.Ring.Open(notesPurpose, bind, token)
		var c noteCursor
		if err != nil || json.Unmarshal(raw, &c) != nil || c.I == uuid.Nil {
			return NotePage{}, BadCursor()
		}
		after = &NotePos{ID: c.I, Pinned: c.P, At: time.UnixMicro(c.T).UTC()}
	}
	rows, err := s.store.NotesPage(ctx, tx, ws, customer, after, n+1)
	if err != nil {
		return NotePage{}, err
	}
	p := NotePage{Nodes: []Note{}}
	if len(rows) > n {
		rows, p.PageInfo.HasNextPage = rows[:n], true
	}
	for _, r := range rows {
		p.Nodes = append(p.Nodes, noteView(r))
	}
	if len(rows) > 0 {
		if s.opt.Ring == nil {
			return NotePage{}, ErrNoCursorKey
		}
		last := rows[len(rows)-1]
		raw, _ := json.Marshal(noteCursor{I: last.ID, P: last.IsPinned, T: last.CreatedAt.UnixMicro()})
		tok, err := s.opt.Ring.Seal(notesPurpose, bind, raw)
		if err != nil {
			return NotePage{}, err
		}
		p.PageInfo.EndCursor = &tok
	}
	return p, nil
}
